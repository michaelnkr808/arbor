package tmuxdesk

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Two captures of one waiting prompt from a real Claude Code 2.1.333 (haiku,
// an 80-column pane, a long sandbox path, so the command and the path wrap),
// taken five seconds apart: the tool's line above the prompt box counts the
// seconds ("· 12s", then "⏺ ... · 17s"). A user's A then 1 met this and
// got "The screen changed; look again" every time.
const (
	timerEarly = "claude-2.1.333-permission-timer-12s.txt"
	timerLate  = "claude-2.1.333-permission-timer-17s.txt"
)

func TestAWaitingPromptWhoseTimerTicksIsAnswered(t *testing.T) {
	early, late := realScreen(t, timerEarly), realScreen(t, timerLate)
	if early == late {
		t.Fatal("the two captures are the same; the test needs the ticking timer")
	}
	want := promptOf(early)
	if want.Kind != PromptClaudePermission || len(want.Options) != 4 {
		t.Fatalf("the real 2.1.333 prompt is not recognised: %+v", want)
	}
	d, log := answerDesk(t, late)
	label, err := d.AnswerChoice(context.Background(), agTarget, want, 1)
	if err != nil {
		t.Fatalf("A then 1 on a prompt whose timer ticked: %v", err)
	}
	if got := typed(t, log); len(got) != 1 || got[0][len(got[0])-1] != "1" {
		t.Errorf("typed %q, want only the digit 1", got)
	}
	if label != "1 Yes" {
		t.Errorf("label = %q", label)
	}
}

// What would be approved is still compared: a different command, a different
// option, or no prompt at all is refused and nothing is typed.
func TestATickingPromptThatReallyChangedIsRefused(t *testing.T) {
	early, late := realScreen(t, timerEarly), realScreen(t, timerLate)
	want := promptOf(early)
	changed := map[string]string{
		"another command":  strings.Replace(late, "│ mkdir -p", "│ rm -rf  ", 1),
		"another path":     strings.ReplaceAll(late, "agent-pn/sub/dir", "agent-pn/sub/xyz"),
		"another option 2": strings.Replace(late, "don’t ask again for: mkdir *", "don’t ask again for: rm *", 1),
		"another question": strings.Replace(late, "Do you want to proceed?", "Do you want to delete?", 1),
		"the prompt gone":  "⏺ Done.\n\n❯ \n",
	}
	for name, screen := range changed {
		if screen == late && name != "the prompt gone" {
			t.Fatalf("%s: the edit did not apply", name)
		}
		d, log := answerDesk(t, screen)
		if _, err := d.AnswerChoice(context.Background(), agTarget, want, 1); !errors.Is(err, ErrScreenChanged) {
			t.Errorf("%s: err = %v, want ErrScreenChanged", name, err)
		}
		if len(typed(t, log)) != 0 {
			t.Errorf("%s: typed %q", name, typed(t, log))
		}
	}
}

// Claude's tip wraps in an 80-column pane ("... choose \"switch to auto
// mode\"", then "below"): the wrapped tail is left out with the tip, and the
// tool's description under it stays. In a wide pane the tip does not wrap and
// the line under it (the description) stays.
func TestAWrappedTipLeavesNoTail(t *testing.T) {
	above := promptOf(realScreen(t, timerEarly)).Above()
	if len(above) < 2 || above[0] != "Bash command" || above[1] != "Run shell command" {
		t.Errorf("Above starts %q, want the title then the description (no \"below\")", above[:min(3, len(above))])
	}
	wide := promptOf(realScreen(t, "claude-2.1.323-permission.txt")).Above()
	if len(wide) < 2 || wide[1] != "Create empty file zz.txt in scratchpad repo directory" {
		t.Errorf("in a wide pane the description went: %q", wide[:min(3, len(wide))])
	}
}

// Whether Claude shows its tip or not (it comes and goes), the prompt is the
// same one, and the answer goes through.
func TestATipThatComesOrGoesIsTheSamePrompt(t *testing.T) {
	with := realScreen(t, timerEarly)
	var kept []string
	for _, l := range strings.Split(with, "\n") {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "Tip: ") || t == "below" {
			continue
		}
		kept = append(kept, l)
	}
	without := strings.Join(kept, "\n")
	if without == with {
		t.Fatal("the capture has no tip to take away")
	}
	if a, b := ParsePrompt(with).Block, ParsePrompt(without).Block; a != b {
		t.Fatalf("the tip changes the block:\nwith:\n%s\nwithout:\n%s", a, b)
	}
	for _, pair := range [][2]string{{with, without}, {without, with}} {
		d, log := answerDesk(t, pair[1])
		if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(pair[0]), 1); err != nil {
			t.Errorf("refused when the tip came or went: %v", err)
		}
		if got := typed(t, log); len(got) != 1 {
			t.Errorf("typed %q", got)
		}
	}
}

// A list line says what the agent asks: the tool and the whole command, its
// wrapped pieces joined back.
func TestPromptSummaryIsTheToolAndTheCommand(t *testing.T) {
	got := promptOf(realScreen(t, timerEarly)).Summary()
	want := "Bash command: mkdir -p /tmp/arbor-proj/dc58d51d-f97c-459a-a7ca-38cd550ff70d/scratchpad/arbor-sandbox-for-the-prompt-test/projects/a-rather-long-project-folder-name/worktrees/agent-pn/sub/dir"
	if got != want {
		t.Errorf("Summary = %q\nwant      %q", got, want)
	}
}

// The right pane shows what the prompt is about: the tool, the wrapped
// command with its long path, and the question, without the box's rules.
func TestAboveOfAWrappedPromptShowsTheCommand(t *testing.T) {
	above := promptOf(realScreen(t, timerEarly)).Above()
	joined := strings.Join(above, "\n")
	for _, want := range []string{"Bash command", "│ mkdir -p /tmp/arbor-proj/", "agent-pn/sub/dir", "Do you want to proceed?"} {
		if !strings.Contains(joined, want) {
			t.Errorf("Above lacks %q:\n%s", want, joined)
		}
	}
	for _, l := range above {
		if boxRule(l) {
			t.Errorf("Above has a rule line: %q", l)
		}
	}
	if strings.Contains(joined, "· 12s") {
		t.Errorf("Above has the transcript's timer line:\n%s", joined)
	}
}
