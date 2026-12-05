package tmuxdesk

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// claudeTrustReal is the bottom of a real Claude Code pane on its folder
// trust question, the first time an agent starts in a folder (the capture in
// internal/app/testdata/claude-trust-pane.txt). The cursor is on 1.
const claudeTrustReal = `
 Accessing workspace:

 /tmp/arbor-proj/worktrees/a1

 Quick safety check: Is this a project you created or one you trust? (Like your
 own code, a well-known open source project, or work from your team). If not,
 take a moment to review what's in this folder first.

 Claude Code'll be able to read, edit, and execute files here.

 Security guide

 ❯ 1. Yes, I trust this folder
   2. No, exit

 Enter to confirm · Esc to cancel
`

// claudeTrustOnNo is the same question with the cursor on "No, exit", as a
// user found it: Enter there ends the agent.
var claudeTrustOnNo = strings.Replace(claudeTrustReal, " ❯ 1. Yes, I trust this folder\n   2. No, exit", "   1. Yes, I trust this folder\n ❯ 2. No, exit", 1)

func TestTrustQuestionIsANumberedPrompt(t *testing.T) {
	for name, screen := range map[string]string{"real, cursor on yes": claudeTrustReal, "cursor on no": claudeTrustOnNo, "older shape, no numbers": claudeTrust} {
		p := ParsePrompt(screen)
		if p.Kind != PromptClaudeTrust || !p.Answerable() {
			t.Fatalf("%s: %+v", name, p)
		}
		if p.Label(1) != "Yes, I trust this folder" || p.Label(2) != "No, exit" || len(p.Options) != 2 {
			t.Errorf("%s: options %+v", name, p.Options)
		}
		if got := p.ShortLabel(1); got != "1 Yes, I trust this folder" {
			t.Errorf("%s: short label %q", name, got)
		}
		if above := strings.Join(p.Above(), " "); !strings.Contains(above, "trust this folder") {
			t.Errorf("%s: the right pane would not say what it asks: %q", name, above)
		}
		if ok, _ := ReplyReady(screen, ProgramClaude); ok {
			t.Errorf("%s: a reply could be typed into the question", name)
		}
	}
	// Where the cursor is, and what is drawn above the dialog, change nothing
	// that is compared: only the dialog's own lines are.
	a, b := ParsePrompt(claudeTrustReal), ParsePrompt(claudeTrustOnNo)
	c := ParsePrompt("╭───────────────╮\n│ ✻ Welcome to Claude Code │\n╰───────────────╯\n$ claude --resume\n" + claudeTrustReal)
	if a.Block != b.Block || a.Block != c.Block {
		t.Errorf("blocks differ:\n%q\n%q\n%q", a.Block, b.Block, c.Block)
	}
	if strings.Contains(a.Block, "❯") {
		t.Errorf("the cursor mark is in the block: %q", a.Block)
	}
	// Not the question: no footer, the choices elsewhere, model text.
	for name, screen := range map[string]string{
		"no footer":   strings.Replace(claudeTrustReal, "Enter to confirm · Esc to cancel", "", 1),
		"two cursors": strings.Replace(claudeTrustReal, "   2. No, exit", " ❯ 2. No, exit", 1),
		"no question": strings.Replace(claudeTrustReal, "Is this a project you created or one you trust?", "Hello.", 1),
		"model text":  "I would say: Yes, I trust this folder, or No, exit.\n",
	} {
		if p := ParsePrompt(screen); p.Kind == PromptClaudeTrust || p.Answerable() {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

// Regression: the cursor sits on "No, exit". A then 1 moves it up to
// "Yes, I trust this folder", looks again, and only then presses Enter.
func TestTrustAnswerMovesTheCursorToYesThenPressesEnter(t *testing.T) {
	d, log := answerDesk(t, claudeTrustOnNo, claudeTrustReal)
	label, err := d.AnswerChoice(context.Background(), agTarget, promptOf(claudeTrustOnNo), 1)
	if err != nil || label != "1 Yes, I trust this folder" {
		t.Fatalf("label %q, err %v", label, err)
	}
	want := [][]string{{"send-keys", "-t", "%7", "Up"}, {"send-keys", "-t", "%7", "Enter"}}
	if got := typed(t, log); !reflect.DeepEqual(got, want) {
		t.Errorf("typed %q, want %q", got, want)
	}
	// Cursor already on yes: just Enter. Choosing 2 from there: Down, Enter.
	d, log = answerDesk(t, claudeTrustReal)
	if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(claudeTrustReal), 1); err != nil {
		t.Fatal(err)
	}
	if got := typed(t, log); !reflect.DeepEqual(got, [][]string{{"send-keys", "-t", "%7", "Enter"}}) {
		t.Errorf("typed %q", got)
	}
	d, log = answerDesk(t, claudeTrustReal, claudeTrustOnNo)
	if label, err := d.AnswerChoice(context.Background(), agTarget, promptOf(claudeTrustReal), 2); err != nil || label != "2 No, exit" {
		t.Fatalf("label %q, err %v", label, err)
	}
	if got := typed(t, log); !reflect.DeepEqual(got, [][]string{{"send-keys", "-t", "%7", "Down"}, {"send-keys", "-t", "%7", "Enter"}}) {
		t.Errorf("typed %q", got)
	}
	// The older shape (no numbers, "No, exit" drawn first): 1 is still yes.
	onYes := strings.Replace(strings.Replace(claudeTrust, " ❯ No, exit", "   No, exit", 1), "   Yes, I trust this folder", " ❯ Yes, I trust this folder", 1)
	d, log = answerDesk(t, claudeTrust, onYes)
	if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(claudeTrust), 1); err != nil {
		t.Fatal(err)
	}
	if got := typed(t, log); !reflect.DeepEqual(got, [][]string{{"send-keys", "-t", "%7", "Down"}, {"send-keys", "-t", "%7", "Enter"}}) {
		t.Errorf("older shape typed %q", got)
	}
}

func TestTrustAnswerStopsWhenTheScreenIsNotWhatWasChosenFrom(t *testing.T) {
	want := promptOf(claudeTrustOnNo)
	// Gone before anything is pressed.
	d, log := answerDesk(t, claudeIdle)
	if _, err := d.AnswerChoice(context.Background(), agTarget, want, 1); !errors.Is(err, ErrScreenChanged) || len(typed(t, log)) != 0 {
		t.Errorf("gone: err %v typed %q", err, typed(t, log))
	}
	// The cursor did not move to yes: no Enter (Enter there would exit).
	d, log = answerDesk(t, claudeTrustOnNo, claudeTrustOnNo)
	if _, err := d.AnswerChoice(context.Background(), agTarget, want, 1); !errors.Is(err, ErrScreenChanged) {
		t.Errorf("cursor stuck: err %v", err)
	}
	for _, k := range typed(t, log) {
		if k[len(k)-1] == "Enter" {
			t.Errorf("Enter pressed with the cursor on No: %q", typed(t, log))
		}
	}
	// Another folder's question: nothing is typed.
	other := strings.Replace(claudeTrustOnNo, "/tmp/arbor-proj/worktrees/a1", "/tmp/elsewhere", 1)
	d, log = answerDesk(t, other)
	if _, err := d.AnswerChoice(context.Background(), agTarget, want, 1); !errors.Is(err, ErrScreenChanged) || len(typed(t, log)) != 0 {
		t.Errorf("another folder: err %v typed %q", err, typed(t, log))
	}
}

// The question Claude Code asks for a folder added with --add-dir (an agent started with the
// owner's extra flags), as captured from a real claude: the cursor starts on No.
const claudeAddDirReal = `
 Adding a new directory:
 /Users/me/data

 This session hasn't worked here before. Is this a directory you created or one you trust?
 Claude Code'll be able to read, edit, and execute files here. Its skills, commands, and agents load and can run commands, and so can the git
 settings of its repository. Your answer holds for this session. Starting Claude Code in this directory and trusting it there lasts, and covers its
 whole repository or everything below it.

 Security guide

 ❯ No, exit
   Yes, add it

 Enter to confirm · Esc to cancel
`

func TestTheAddDirQuestionIsAnAnswerableTrustPrompt(t *testing.T) {
	p := ParsePrompt(claudeAddDirReal)
	if p.Kind != PromptClaudeTrust || !p.Answerable() {
		t.Fatalf("not an answerable prompt: %+v", p)
	}
	if p.Label(1) != "Yes, add it" || p.Label(2) != "No, exit" {
		t.Errorf("options %+v", p.Options)
	}
	if above := strings.Join(p.Above(), " "); !strings.Contains(above, "--add-dir") || !strings.Contains(above, "/Users/me/data") {
		t.Errorf("the right pane would not say what it asks: %q", above)
	}
	if ok, _ := ReplyReady(claudeAddDirReal, ProgramClaude); ok {
		t.Error("a reply could be typed into the question")
	}
	// A then 1 moves the cursor from No up to Yes, looks again, then Enter.
	onYes := strings.Replace(strings.Replace(claudeAddDirReal, " ❯ No, exit", "   No, exit", 1), "   Yes, add it", " ❯ Yes, add it", 1)
	d, log := answerDesk(t, claudeAddDirReal, onYes)
	if label, err := d.AnswerChoice(context.Background(), agTarget, promptOf(claudeAddDirReal), 1); err != nil || label != "1 Yes, add it" {
		t.Fatalf("label %q, err %v", label, err)
	}
	if got := typed(t, log); !reflect.DeepEqual(got, [][]string{{"send-keys", "-t", "%7", "Down"}, {"send-keys", "-t", "%7", "Enter"}}) {
		t.Errorf("typed %q", got)
	}
}
