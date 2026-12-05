package agentsview

import (
	"strconv"
	"strings"
	"testing"
)

// Regression: later A then 1 on the same prompt "says nothing at all": a
// screen read between the two keys ended answer mode without a word, and the
// digit then fell through. Now the read that ends the mode says why, and
// nothing is typed.
func TestAnswerModeEndedByANewScreenSaysWhy(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	r.key("A")
	if !r.s.agents.Answer.Mode.On {
		t.Fatalf("A did not start answer mode; notice %q", r.h.notice)
	}
	changed := strings.Replace(permScreen, "ls -la", "rm -rf ~", 1)
	r.seePrompt(changed)
	r.s.handlePreview(PreviewMsg{Name: "ag", Pane: "%7", Text: "x", Prompt: r.s.agents.Preview.Prompt})
	if r.s.agents.Answer.Mode.On {
		t.Fatal("answer mode outlived the question it was opened for")
	}
	if !strings.Contains(r.h.notice, "nothing was pressed") {
		t.Errorf("notice %q, want it to say why the next digit does nothing", r.h.notice)
	}
	if got := r.typed(); len(got) != 0 {
		t.Errorf("typed %q", got)
	}
}

// After A the bottom line says which keys answer.
func TestAnswerModeSaysWhichKeysAnswer(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	r.key("A")
	if !r.s.agents.Answer.Mode.On || r.h.notice != "Press 1-3 to answer, Esc to cancel" {
		t.Errorf("mode %v notice %q", r.s.agents.Answer.Mode.On, r.h.notice)
	}
}

// A digit that is not one of the listed options is not a silent key.
func TestADigitThatIsNoOptionSaysSo(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	cmd, used := r.choose("7") // the prompt has three options
	if cmd != nil || !used {
		t.Fatalf("cmd %v used %v", cmd != nil, used)
	}
	if r.h.notice != "There is no option 7; nothing was pressed" {
		t.Errorf("notice %q", r.h.notice)
	}
	if got := r.typed(); len(got) != 0 {
		t.Errorf("typed %q", got)
	}
}

// The right pane's waiting question is the prompt and its options, and
// nothing for an idle agent.
func TestWaitingPromptIsTheQuestionAndItsOptions(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	got := strings.Join(r.s.WaitingPrompt(60, 30), "\n")
	for _, want := range []string{"ls -la", "Do you want to proceed?", "1  Yes", "3  No"} {
		if !strings.Contains(got, want) {
			t.Errorf("WaitingPrompt lacks %q:\n%s", want, got)
		}
	}
	r.seePrompt(idleClaudeScreen)
	if w := r.s.WaitingPrompt(60, 30); w != nil {
		t.Errorf("an idle agent has a waiting prompt: %q", w)
	}
}

// A long command in a small pane: nothing the owner approves is cut short.
// Lines wrap to the width (a long path is shown whole), the options always
// show, and when the command does not fit, the tool and the command's start
// stay with the question, and one line says how many lines are hidden.
func TestWaitingPromptWrapsAndSaysWhatIsHidden(t *testing.T) {
	path := "/private/tmp/" + strings.Repeat("a-long-folder-name/", 6) + "end.txt" // about 130 characters
	var cmd []string
	for i := 0; i < 20; i++ {
		cmd = append(cmd, " │ step"+strconv.Itoa(i))
	}
	screen := strings.Repeat("─", 40) + "\n Bash command\n Run a long script\n╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌\n │ touch " + path + "\n" + strings.Join(cmd, "\n") +
		"\n╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌\n Do you want to proceed?\n ❯ 1. Yes\n   2. Yes, and don't ask again\n   3. No\n Esc to cancel · Tab to amend\n"
	r := newAnswerRig(t, screen)
	r.seePrompt(screen)
	if !r.s.agents.Preview.Prompt.Answerable() {
		t.Fatalf("the test prompt is not recognised: %+v", r.s.agents.Preview.Prompt)
	}
	lines := r.s.WaitingPrompt(40, 16)
	got := strings.Join(lines, "\n")
	if len(lines) > 16 {
		t.Errorf("%d lines in a 16-line pane:\n%s", len(lines), got)
	}
	for _, l := range lines {
		if n := len([]rune(l)); n > 40 {
			t.Errorf("a line of %d columns in a 40-column pane: %q", n, l)
		}
	}
	if !strings.HasPrefix(got, "Bash command") {
		t.Errorf("the tool name is not first:\n%s", got)
	}
	if !strings.Contains(strings.ReplaceAll(got, "\n", ""), path) {
		t.Errorf("the long path is not shown whole:\n%s", got)
	}
	spaced := strings.Join(lines, " ")
	for _, want := range []string{"more lines hidden; Enter shows the whole prompt", "Do you want to proceed?", "1  Yes", "3  No"} {
		if !strings.Contains(spaced, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	// A tall pane shows every line and hides nothing.
	if all := strings.Join(r.s.WaitingPrompt(200, 60), "\n"); strings.Contains(all, "hidden") || !strings.Contains(all, "step19") || !strings.Contains(all, path) {
		t.Errorf("a tall wide pane does not show it all:\n%s", all)
	}
}
