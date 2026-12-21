package tmuxdesk

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func pasteGuardOf(name string, lines bool) []string {
	return agentGuard{pane: "%7", token: name, pid: agTarget.PID, name: "claude"}.args("paste-buffer -p -d -b "+name+" -t %7", "delete-buffer -b "+name+" ; display-message -p "+pasteRefused, lines)
}

func refusingTmux(t *testing.T, d *Desk) {
	t.Helper()
	bin, err := filepath.Abs("testdata/fake-tmux-refuse.sh")
	if err != nil {
		t.Fatal(err)
	}
	d.TmuxBin = bin
}

func goneAfter(d *Desk, reads int32) {
	var n atomic.Int32
	d.ReadProcessTable = func(context.Context) (map[int]int, error) {
		if n.Add(1) > reads {
			return map[int]int{100: 1}, nil
		}
		return map[int]int{4242: 100, 100: 1}, nil
	}
}

func enterPressed(got [][]string) bool {
	for _, c := range got {
		if len(c) > 0 && c[0] == "send-keys" && c[len(c)-1] == "Enter" {
			return true
		}
	}
	return false
}

func guardedEnter(t *testing.T, log string) []string {
	t.Helper()
	for _, c := range calls(t, log) {
		if c[0] == "if-shell" && strings.Contains(strings.Join(c, " "), "send-keys -t %7 Enter") {
			return c
		}
	}
	return nil
}

func TestTheEnterGoesThroughTheGuard(t *testing.T) {
	d, log := answerDesk(t, claudeIdle, typedIdle("hello"))
	if _, err := d.Reply(context.Background(), agTarget, ProgramClaude, "hello"); err != nil {
		t.Fatal(err)
	}
	c := guardedEnter(t, log)
	if len(c) != 6 || c[3] != "kill -0 4242" || !strings.Contains(c[4], "#{==:#{pane_current_command},claude}") || !strings.Contains(c[4], "-enter|") {
		t.Errorf("the Enter call %q", c)
	}
}

func TestAnEnterTheGuardRefusesIsNotPressed(t *testing.T) {
	for _, c := range []struct {
		name  string
		reads int32
		want  error
		not   error
	}{
		{"the agent still runs", 99, ErrLeftInBox, ErrTypedAtShell},
		{"the agent ended", 1, ErrEndedWhilePasting, ErrLeftInBox},
	} {
		d, log := answerDesk(t, claudeIdle, typedIdle("hello"))
		goneAfter(d, c.reads)
		refusingTmux(t, d)
		t.Setenv("FAKE_TMUX_REFUSE_ENTER", "1")
		_, err := d.Reply(context.Background(), agTarget, ProgramClaude, "hello")
		if !errors.Is(err, c.want) || errors.Is(err, c.not) || enterPressed(typed(t, log)) {
			t.Errorf("%s: err %v, typed %q", c.name, err, typed(t, log))
		}
	}
}

func TestAPasteTheGuardRefusesTypesNothing(t *testing.T) {
	for _, c := range []struct {
		name  string
		reads int32
		want  error
	}{
		{"the agent still runs", 99, ErrScreenChanged},
		{"the agent ended", 1, ErrNotAgent},
	} {
		d, log := answerDesk(t, claudeIdle, typedIdle("hello"))
		goneAfter(d, c.reads)
		refusingTmux(t, d)
		t.Setenv("FAKE_TMUX_REFUSE_PASTE", "1")
		_, err := d.Reply(context.Background(), agTarget, ProgramClaude, "hello")
		if !errors.Is(err, c.want) || errors.Is(err, ErrPasteTried) || enterPressed(typed(t, log)) {
			t.Errorf("%s: err %v, typed %q", c.name, err, typed(t, log))
		}
	}
}

func TestALookThatCannotTellSaysSo(t *testing.T) {
	d, log := answerDesk(t, claudeIdle, "something else\n")
	var n atomic.Int32
	d.ReadProcessTable = func(context.Context) (map[int]int, error) {
		if n.Add(1) > 1 {
			return nil, errors.New("ps failed")
		}
		return map[int]int{4242: 100, 100: 1}, nil
	}
	_, err := d.Reply(context.Background(), agTarget, ProgramClaude, "hello")
	if !errors.Is(err, ErrPasteUnknown) || !errors.Is(err, ErrPasteTried) || errors.Is(err, ErrLeftInBox) || enterPressed(typed(t, log)) {
		t.Errorf("err %v, typed %q", err, typed(t, log))
	}
}

func TestTheReviewersScreensAreNotTheInput(t *testing.T) {
	frozen := "\n────────────────────────────────\n❯ \n────────────────────────────────\n  ? for shortcuts\n"
	for name, c := range map[string]struct {
		screen string
		codex  bool
	}{
		"the wrapper's prompt under the box": {frozen + "bash: line 1: 123 Killed: 9  claude\nwrapped$ touch /tmp/ran\n", false},
		"a prompt that is the box's mark":    {frozen + "bash: line 1: 123 Killed: 9  claude\n❯ touch /tmp/ran\n", false},
		"a shell under Codex's line":         {"  gpt\n\n› \n\n  ? for shortcuts\nTerminated: 15\ncodex-shell$ touch /tmp/ran\n", true},
	} {
		started := pastedStart
		if c.codex {
			started = pastedStartCodex
		}
		if started(c.screen, "touch /tmp/ran") {
			t.Errorf("%s: the shell's line counts as the input", name)
		}
	}
	if !pastedStart(typedIdle("touch /tmp/ran"), "touch /tmp/ran") || !pastedStartCodex("  gpt\n\n› touch /tmp/ran\n\n  ? for shortcuts\n", "touch /tmp/ran") {
		t.Error("the input itself is not read")
	}
}

func TestTheReviewersScreensGetNoEnter(t *testing.T) {
	frozen := "\n────────────────────────────────\n❯ \n────────────────────────────────\n  ? for shortcuts\n"
	for name, after := range map[string]string{
		"the wrapper's prompt":            frozen + "bash: line 1: 123 Killed: 9  claude\nwrapped$ touch /tmp/ran\n",
		"a prompt that is the box's mark": frozen + "bash: line 1: 123 Killed: 9  claude\n❯ touch /tmp/ran\n",
	} {
		d, log := answerDesk(t, claudeIdle, after)
		goneAfter(d, 1)
		_, err := d.Reply(context.Background(), agTarget, ProgramClaude, "touch /tmp/ran")
		if !errors.Is(err, ErrTypedAtShell) || errors.Is(err, ErrLeftInBox) || enterPressed(typed(t, log)) {
			t.Errorf("%s: err %v, typed %q", name, err, typed(t, log))
		}
	}
}

func TestACodexPasteChecksTheProgramInFront(t *testing.T) {
	d, log := answerDesk(t, idleScreen, "  gpt\n\n› hello codex\n\n  ? for shortcuts\n")
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tcodex\t100\tcodex")
	if _, err := d.Reply(context.Background(), Target{PaneID: "%7", Session: "ag"}, ProgramCodex, "hello codex"); err != nil {
		t.Fatal(err)
	}
	got := typed(t, log)
	if len(got) == 0 || !strings.Contains(strings.Join(got[0], " "), "#{==:#{pane_current_command},codex}") {
		t.Errorf("the paste call %q", got)
	}
}

func TestOnShellLineWantsMoreThanALetter(t *testing.T) {
	if onShellLine("conversation\nKilled: 9 claude\nmy-laptop:~ you$ \n", "y") {
		t.Error("a one-letter reply counts as on the shell's line")
	}
}
