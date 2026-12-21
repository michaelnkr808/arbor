package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func realAgyScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "antigravity", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const agyGeneratingWithQuote = `> explain the prompt
Antigravity asked "Run this command?" and then I answered it.
Do you trust this folder?
⣾  Generating...
────────────────────────────────────────────────────────────────────
>
────────────────────────────────────────────────────────────────────
esc to cancel                                                        accept-edits · Gemini 4 Hydrogen · high
`

const agyIdleWithQuote = `> what does it ask
It asks:

Requesting permission for:
   ls

Run this command?
> 1. Yes, run command
  4. No, cancel

  ↑/↓ Navigate · tab Amend · ctrl+g edit/expand command

────────────────────────────────────────────────────────────────────
>
────────────────────────────────────────────────────────────────────
? for shortcuts                                                      accept-edits · Gemini 4 Hydrogen · high
`

func TestARealAntigravityPermissionAndTrustQuestionNeedYou(t *testing.T) {
	for _, c := range []struct {
		file, reason string
	}{
		{"03-t2.txt", "Run this command? ls"},
		{"04-perm-later.txt", "Run this command? ls"},
		{"01-start.txt", "Do you trust this folder?"},
	} {
		screen := realAgyScreen(t, c.file)
		state, model := AntigravityScreen(screen)
		if state != CodexNeedsYou || model != "Gemini 4 Hydrogen" {
			t.Errorf("%s: %q %q", c.file, state, model)
		}
		if got := AntigravityAsks(screen); got != c.reason {
			t.Errorf("%s: reason %q, want %q", c.file, got, c.reason)
		}
	}
}

func TestARealAntigravityIdleScreenStaysIdle(t *testing.T) {
	screen := realAgyScreen(t, "01b-after-trust.txt")
	if state, model := AntigravityScreen(screen); state != CodexIdle || model != "Gemini 4 Hydrogen" {
		t.Errorf("%q %q", state, model)
	}
	if got := AntigravityAsks(screen); got != "" {
		t.Errorf("reason %q", got)
	}
}

func TestAnAntigravityScreenWithAQuestionInItsReplyIsNotAsking(t *testing.T) {
	for name, c := range map[string]struct {
		screen string
		state  CodexState
	}{
		"generating": {agyGeneratingWithQuote, CodexWorking},
		"idle":       {agyIdleWithQuote, CodexIdle},
	} {
		if state, _ := AntigravityScreen(c.screen); state != c.state {
			t.Errorf("%s: %q, want %q", name, state, c.state)
		}
		if got := AntigravityAsks(c.screen); got != "" {
			t.Errorf("%s: reason %q", name, got)
		}
	}
}

func TestAnAntigravityQuestionPicksUpTheNavigatedOptionAndAWrappedCommand(t *testing.T) {
	screen := strings.Join([]string{
		"Requesting permission for:",
		"   git status --short",
		"   && ls",
		"",
		"Run this command?",
		"  1. Yes, run command",
		"> 2. Yes, and always allow",
		"  4. No, cancel",
		"",
		"  ↑/↓ Navigate · tab Amend",
		"esc to cancel                            accept-edits · Gemini 4 Hydrogen · high",
	}, "\n")
	if state, _ := AntigravityScreen(screen); state != CodexNeedsYou {
		t.Errorf("%q", state)
	}
	if got := AntigravityAsks(screen); got != "Run this command? git status --short && ls" {
		t.Errorf("reason %q", got)
	}
}

func TestAnAntigravityRowThatAsksNeedsYouWithItsQuestion(t *testing.T) {
	s := &State{}
	p := CodexPane{Name: "ag", Runtime: "agy", State: CodexNeedsYou, Asks: "Run this command? ls"}
	row := s.basicRow(p)
	if !row.NeedsYou() || row.Asks != "Run this command? ls" || row.Rank != RankNeedsYou {
		t.Fatalf("row %+v", row)
	}
	if d := s.basicDetail(row); !strings.Contains(d.Reason, "Run this command? ls") || !strings.Contains(d.Reason, "pane") {
		t.Errorf("reason %q", d.Reason)
	}
	p.State = CodexWorking
	if row := s.basicRow(p); row.NeedsYou() || row.Asks != "" || row.State != string(CodexWorking) {
		t.Errorf("answered row %+v", row)
	}
	p.State = CodexIdle
	if row := s.basicRow(p); row.NeedsYou() || row.State != string(CodexIdle) {
		t.Errorf("idle row %+v", row)
	}
}
