package tmuxdesk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func grokScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "grok", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRealGrokScreensReadAsTheyLook(t *testing.T) {
	for name, want := range map[string]NotReady{
		"idle-empty":            Ready,
		"idle-empty-80x24":      Ready,
		"idle-draft":            Ready,
		"idle-draft-80x24":      Ready,
		"pasted-two-lines":      Ready,
		"pasted-fourteen-lines": Ready,
		"slash-menu":            NotReadyMenu,
		"exit-picked":           NotReadyMenu,
		"exit-picked-80x24":     NotReadyMenu,
		"file-menu":             NotReadyMenu,
		"box-not-focused":       NotReadyNoInput,
		"box-not-focused-80x24": NotReadyNoInput,
		"trust-question":        NotReadyAsking,
	} {
		if got, why := GrokReadiness(grokScreen(t, name)); got != want {
			t.Errorf("%s: readiness %v (%q), want %v", name, got, why, want)
		}
	}
}

func TestGrokIdleAtAnEmptyBoxOnlyWhenNothingIsTyped(t *testing.T) {
	for name, want := range map[string]string{
		"idle-empty":       "",
		"idle-empty-80x24": "",
		"idle-draft":       GrokDraftWhy,
		"pasted-two-lines": GrokDraftWhy,
		"slash-menu":       GrokMenuWhy,
		"box-not-focused":  GrokUnfocusedWhy,
		"trust-question":   GrokAsksWhy,
	} {
		if got := GrokNotIdle(grokScreen(t, name)); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestGrokModelIsReadFromItsBox(t *testing.T) {
	if got := GrokModel(grokScreen(t, "idle-empty")); got != "Grok 4.7" {
		t.Fatalf("model %q", got)
	}
}

func grokWorkingScreen(base, row string) string {
	lines := strings.Split(strings.TrimRight(base, "\n"), "\n")
	at := 0
	for i, l := range lines {
		if strings.Contains(l, "╭") && strings.Contains(l, "╮") {
			at = i
		}
	}
	out := append([]string{}, lines[:at]...)
	out = append(out, row)
	return strings.Join(append(out, lines[at:]...), "\n")
}

func TestAGrokTurnStatusRowOrAQueuedFooterReadsWorking(t *testing.T) {
	idle := grokScreen(t, "idle-empty")
	for name, screen := range map[string]string{
		"status row":    grokWorkingScreen(idle, "  ⸬ Reading files · 12s                                                          [stop]"),
		"waiting":       grokWorkingScreen(idle, "  ◎  1 command still running · send a message to interrupt"),
		"queued footer": strings.Replace(grokScreen(t, "idle-draft"), "Enter:send", "Enter:queue", 1),
	} {
		if got, _ := GrokReadiness(screen); got != NotReadyWorking {
			t.Errorf("%s: %v, want working", name, got)
		}
		if why := grokQuitReady(screen); why != "it is working" {
			t.Errorf("%s: quit %q", name, why)
		}
	}
}

func TestAnUnknownFooterHintIsNeverReady(t *testing.T) {
	screen := strings.Replace(grokScreen(t, "idle-empty"), "Shift+Tab:mode", "Tab:permission", 1)
	if got, _ := GrokReadiness(screen); got == Ready {
		t.Fatal("a footer naming a card read ready")
	}
}

func TestGrokPastedWantsTheWholeTextOrItsStandIn(t *testing.T) {
	if !grokPasted(grokScreen(t, "pasted-two-lines"), "first line of text\nsecond line here") {
		t.Error("two lines not seen")
	}
	if grokPasted(grokScreen(t, "pasted-two-lines"), "first line of text") {
		t.Error("a part was taken for the whole")
	}
	long := make([]string, 14)
	for i := range long {
		long[i] = "line"
	}
	if !grokPasted(grokScreen(t, "pasted-fourteen-lines"), strings.Join(long, "\n")) {
		t.Error("the stand-in for fourteen lines not seen")
	}
	if grokPasted(grokScreen(t, "pasted-fourteen-lines"), strings.Join(long[:5], "\n")) {
		t.Error("a stand-in for another count was taken")
	}
	if grokPasted(grokScreen(t, "idle-empty"), "anything") {
		t.Error("an empty box was taken as pasted")
	}
}

func TestGrokRepliesItWouldNotSendAsWordsAreRefused(t *testing.T) {
	for text, bad := range map[string]bool{
		"& do this in the cloud": true,
		"look at @READ":          true,
		"look at @README please": false,
		"fix it":                 false,
		"a & b":                  false,
	} {
		if got := GrokReplyProblem(text) != ""; got != bad {
			t.Errorf("%q: refused %v, want %v", text, got, bad)
		}
	}
}

func TestGrokQuitIsTypedOnlyAtAnEmptyBox(t *testing.T) {
	for name, want := range map[string]string{
		"idle-empty":            "",
		"idle-draft":            "something is already typed in its input box",
		"trust-question":        "it is asking a question",
		"box-not-focused":       GrokUnfocusedWhy,
		"slash-menu":            GrokMenuWhy,
		"idle-empty-80x24":      GrokNotIdleWhy,
		"working-shell-command": "it is working",
		"shell-mode-empty":      "its input box is not on screen",
	} {
		if got := grokQuitReady(grokScreen(t, name)); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestGrokQuitWantsItsIdleFooterAndModelNotJustNoSignOfWork(t *testing.T) {
	idle := grokScreen(t, "idle-empty")
	if grokQuitReady(idle) != "" {
		t.Fatal("the real idle screen is not idle")
	}
	for name, screen := range map[string]string{
		"no hints":                   strings.Replace(idle, "Shift+Tab:mode  │  Ctrl+x:shortcuts", "                                 ", 1),
		"only the shortcuts":         strings.Replace(idle, "Shift+Tab:mode  │  Ctrl+x:shortcuts", "Ctrl+x:shortcuts                 ", 1),
		"a hint it never shows idle": strings.Replace(idle, "Shift+Tab:mode  │  Ctrl+x:shortcuts", "Shift+Tab:mode  │  Ctrl+c:cancel   ", 1),
		"no model in its border":     strings.Replace(idle, "Grok 4.7 · auto-review", "Run shell command     ", 1),
	} {
		if got := grokQuitReady(screen); got == "" {
			t.Errorf("%s: read as idle", name)
		}
	}
}

func TestARealGrokShellCommandReadsWorking(t *testing.T) {
	screen := grokScreen(t, "working-shell-command")
	if got := GrokNotIdle(screen); got != GrokWorkingWhy {
		t.Errorf("%q", got)
	}
	if r, _ := GrokReadiness(screen); r != NotReadyWorking {
		t.Errorf("readiness %v", r)
	}
}

func TestARealGrokTurnReadsWorkingUntilItFinishes(t *testing.T) {
	for _, name := range []string{"turn-waiting", "turn-thinking"} {
		screen := grokScreen(t, name)
		if got := GrokNotIdle(screen); got != GrokWorkingWhy {
			t.Errorf("%s: %q", name, got)
		}
		if got := grokQuitReady(screen); got != "it is working" {
			t.Errorf("%s: quit %q", name, got)
		}
	}
	for _, name := range []string{"turn-finished", "turn-wrapup-answer"} {
		screen := grokScreen(t, name)
		if got := GrokNotIdle(screen); got != "" {
			t.Errorf("%s: %q", name, got)
		}
		if got := grokQuitReady(screen); got != "" {
			t.Errorf("%s: quit %q", name, got)
		}
		if got := GrokModel(screen); got != "Grok 4.7" {
			t.Errorf("%s: model %q", name, got)
		}
	}
}
