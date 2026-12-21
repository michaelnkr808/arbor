package tmuxdesk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The screens of the real Antigravity CLI (1.5.29): idle at its empty box
// (its mode hint is no typed text), and asking for a permission (answered in
// its pane, never by a reply).
func TestAntigravityReadinessOnTheRealScreens(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "agentsview", "testdata", "antigravity", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	idle := read("01b-after-trust.txt")
	if got, why := ReplyReadiness(idle, "agy"); got != Ready {
		t.Errorf("idle: %v %q", got, why)
	}
	if typed, found := AntigravityInputText(idle); typed != "" || !found {
		t.Errorf("idle box: %q %v", typed, found)
	}
	if got, why := ReplyReadiness(read("03-t2.txt"), "agy"); got != NotReadyAsking || why != AntigravityAskingWhy {
		t.Errorf("asking: %v %q", got, why)
	}
	if got, _ := ReplyReadiness(read("01-start.txt"), "agy"); got == Ready {
		t.Error("the trust question read as ready")
	}
}

// A part of the text is taken for the paste only when the box's top is out
// of sight: with the whole box in view, it must hold the whole text and
// nothing else.
func TestAnAntigravityPasteIsTakenInPartOnlyWhenTheBoxTopIsOutOfSight(t *testing.T) {
	rule := strings.Repeat("─", 40)
	status := "? for shortcuts   accept-edits · Gemini 4 Hydrogen · high"
	text := "one two three four five six seven eight nine ten"
	whole := "\n" + rule + "\n> " + text[:30] + "\n  " + text[30:] + "\n" + rule + "\n" + status + "\n"
	if !antigravityPasted(whole, text) {
		t.Error("the whole text in view was not taken")
	}
	partInView := "\n" + rule + "\n> " + text[20:] + "\n" + rule + "\n" + status + "\n"
	if antigravityPasted(partInView, text) {
		t.Error("a part of the text was taken with the box's top in view")
	}
	scrolled := "  " + text[20:] + "\n" + rule + "\n" + status + "\n"
	if !antigravityPasted(scrolled, text) {
		t.Error("the visible part of a box taller than the pane was not taken")
	}
}

// The real Antigravity CLI right after Arbor pasted a reply (80x24, after the
// trust question): the "Auto is now the default agent mode" notice above the
// box, a status row that shows only the mode, model and effort once text is
// typed, and blank rows under it. The paste is seen there, so Enter goes.
func TestAnAntigravityPasteIsSeenOnTheRealScreen(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("testdata", "antigravity", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	const text = "reply with the word MARKERONE only"
	plain, styled := read("05-reply-pasted-not-sent.txt"), read("05-reply-pasted-not-sent.ansi")
	if !antigravityPasted(plain, text) || !antigravityPasted(plainOf(styled), text) {
		t.Error("the pasted reply was not seen in the box")
	}
	if !pastedReady(plain, "agy", text) {
		t.Error("the agent with the paste in its box was not taken as at its box")
	}
	if antigravityPasted(plain, text+" and more") || antigravityPasted(plain, "reply with the word") {
		t.Error("another text was taken for the paste")
	}
	if typed, found := AntigravityInputText(styled); typed != noSpace(text) || !found {
		t.Errorf("the box holds %q (found %v)", typed, found)
	}
	if got, why := ReplyReadiness(plain, "agy"); got != Ready {
		t.Errorf("the agent at its box read as %v %q; the text in it is refused before a paste", got, why)
	}
	working := strings.Replace(plain, "                                                 auto · Gemini 4 Hydrogen · high", "esc to cancel                                    auto · Gemini 4 Hydrogen · high", 1)
	if antigravityPasted(working, text) {
		t.Error("the paste was taken while it works")
	}
}
