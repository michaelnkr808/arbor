package tmuxdesk

import (
	"strings"
	"testing"
)

const grokCard = "  Run rm -rf build?\n\n  1 Yes, allow once\n  2 No\n"

func grokCardAboveBox(t *testing.T, footer string) string {
	t.Helper()
	idle := grokScreen(t, "turn-finished")
	at := strings.LastIndex(idle, "  ╭")
	if at < 0 {
		t.Fatal("the capture has no input box")
	}
	return strings.Replace(idle[:at]+grokCard+idle[at:], "Shift+Tab:mode  │  Ctrl+x:shortcuts", footer, 1)
}

func TestACardOnGrokBuildsScreenHoldsBackAMessageNobodyAskedFor(t *testing.T) {
	for name, screen := range map[string]string{
		"the trust question":              grokScreen(t, "trust-question"),
		"a focused card":                  grokCardAboveBox(t, "Enter:choose  │  Ctrl+x:shortcuts"),
		"a parked card":                   grokCardAboveBox(t, "Tab:question  │  Ctrl+x:shortcuts"),
		"a card over a trimmed footer":    grokCardAboveBox(t, "Ctrl+x:shortcuts"),
		"a card over an empty footer":     grokCardAboveBox(t, ""),
		"a plan that waits for approval":  strings.Replace(grokScreen(t, "turn-finished"), "\n  ╭", "\n  Waiting for plan approval\n  ╭", 1),
		"a turn":                          grokScreen(t, "turn-thinking"),
		"a draft":                         grokScreen(t, "idle-draft"),
		"an empty box without the footer": grokScreen(t, "idle-empty-80x24"),
	} {
		if GrokHoldsBack(screen) == "" {
			t.Errorf("%s: a message would be typed", name)
		}
	}
	for _, name := range []string{"idle-empty", "turn-finished"} {
		if why := GrokHoldsBack(grokScreen(t, name)); why != "" {
			t.Errorf("%s: %s", name, why)
		}
	}
}

func TestACardOnMuseCodesScreenHoldsBackAMessageNobodyAskedFor(t *testing.T) {
	for name, screen := range map[string]string{
		"the trust question":       museCapture(t, "trust-120"),
		"an approval":              museAbove(t, "  Run rm -rf build?", "⟩ 1. Allow once", "  2. Reject once"),
		"a question with choices":  museAbove(t, "  Which branch?", "⟩ 1. main", "  2. Custom answer"),
		"a question by its header": museAbove(t, "  Question Use Up/Down, Space, Left/Right", "  Which branch?", "⟩ 1. main"),
		"a question in free text":  museAbove(t, "  Which branch do you want?", "  send a message to skip"),
		"a long list of choices":   museAbove(t, append([]string{"  Enter to select"}, strings.Split(strings.Repeat("  a choice\n", 14), "\n")...)...),
		"a turn":                   museCapture(t, "working-120"),
		"a draft":                  museCapture(t, "home-draft-120"),
	} {
		if MuseHoldsBack(screen) == "" {
			t.Errorf("%s: a message would be typed", name)
		}
	}
	for _, name := range []string{"home-empty-120", "answered-idle-120", "trust-answered-history-120", "short-turn-done-120", "short-turn-hint-120", "long-turn-hint-120", "recap-hint-120", "resumed-120"} {
		if why := MuseHoldsBack(museCapture(t, name)); why != "" {
			t.Errorf("%s: %s", name, why)
		}
	}
}

func TestAQuestionOnAntigravitysScreenIsNeverReady(t *testing.T) {
	const rule = "────────────────────────────────────────"
	for name, screen := range map[string]string{
		"a permission":              "Requesting permission for:\nrm -rf build\nRun this command?\n> 1. Yes\n  2. No\n  ↑/↓ Navigate · tab Amend\nesc to cancel        auto · model · high\n",
		"a question under the box":  rule + "\n>\n" + rule + "\nRun this command?\n> 1. Yes\n  2. No\n  ↑/↓ Navigate · tab Amend\nesc to cancel        auto · model · high\n",
		"a question with idle mode": "Which branch?\n> 1. main\n  2. dev\n  ↑/↓ Navigate · enter Select\nauto · model · high\n",
	} {
		if r, _ := AntigravityReadiness(screen); r == Ready {
			t.Errorf("%s: a message would be typed", name)
		}
	}
}
