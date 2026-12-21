package agentsview

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAHeldMessageThatLandedOnTheShellSaysSo(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "echo hi")
	r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) {
		if r.pastes() > 0 {
			return map[int]int{100: 1}, nil
		}
		return map[int]int{4242: 100, 100: 1}, nil
	}
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, "Killed: 9  claude\nbash-3.2$ echo hi\n")
	r.tick(t)
	want := "The held message for ag went onto the shell's prompt in ag's pane, not to the agent, which ended as it was pasted: clear that line in ag's pane before pressing Enter there. Arbor won't send it again by itself"
	if r.h.notice != want {
		t.Errorf("notice %q\nwant %q", r.h.notice, want)
	}
	if strings.Contains(r.h.notice, "input box") {
		t.Errorf("the notice points at the input box: %q", r.h.notice)
	}
	for _, c := range r.typed() {
		if strings.HasSuffix(c, " Enter") {
			t.Errorf("an Enter was pressed: %q", r.typed())
		}
	}
	r.reread(t)
	if line := r.s.HeldLine(r.cursor(t)); !strings.Contains(line, "went onto the shell's prompt in ag's pane") || strings.Contains(line, "input box") {
		t.Errorf("line %q", line)
	}
	pastes := r.pastes()
	*now = now.Add(time.Minute)
	r.setScreens(t, "_7", idleClaudeScreen)
	r.tick(t)
	if r.pastes() != pastes {
		t.Errorf("tried again: %q", r.calls())
	}
}

func TestAHeldMessageWhoseAgentEndsBeforeItsEnterIsNotSent(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "echo hi")
	r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) {
		if r.pastes() > 0 {
			return map[int]int{100: 1}, nil
		}
		return map[int]int{4242: 100, 100: 1}, nil
	}
	refuse, err := filepath.Abs("../tmuxdesk/testdata/fake-tmux-refuse.sh")
	if err != nil {
		t.Fatal(err)
	}
	r.s.desk.TmuxBin = refuse
	t.Setenv("FAKE_TMUX_REFUSE_ENTER", "1")
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("echo hi"))
	r.tick(t)
	if strings.HasPrefix(r.h.notice, "Sent") || !strings.Contains(r.h.notice, "may be with the shell in ag's pane") || strings.Contains(r.h.notice, "input box") {
		t.Errorf("notice %q", r.h.notice)
	}
	for _, c := range r.typed() {
		if strings.HasSuffix(c, " Enter") {
			t.Errorf("an Enter was pressed: %q", r.typed())
		}
	}
	pastes := r.pastes()
	*now = now.Add(time.Minute)
	r.setScreens(t, "_7", idleClaudeScreen)
	r.tick(t)
	if r.pastes() != pastes {
		t.Errorf("tried again: %q", r.calls())
	}
}
