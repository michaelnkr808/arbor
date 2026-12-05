package tmuxdesk

import (
	"strings"
	"testing"
)

// A long pasted reply wraps over several lines of Claude's input box, which
// pushes its "❯" line up past the usual composer window. The check after the
// paste must still find it (seen live: a fold summary of about 650
// characters in a 120-column pane), and must still refuse a working agent.
func TestPastedLongReplyIsFoundAndAWorkingAgentIsNot(t *testing.T) {
	text := strings.Repeat("Folded from child: the summary goes on and on about what changed. ", 10)
	var box []string
	words := strings.Fields(text)
	for i := 0; i < len(words); i += 14 {
		box = append(box, strings.Join(words[i:min(i+14, len(words))], " "))
	}
	rule := strings.Repeat("─", 100)
	screen := "⏺ Done.\n\n" + rule + "\n❯ " + strings.Join(box, "\n  ") + "\n" + rule + "\n  ⏵⏵ accept edits on (shift+tab to cycle)\n"
	if len(box) < 8 {
		t.Fatalf("the box is only %d lines; make the text longer", len(box))
	}
	if ok, why := ReplyReady(screen, ProgramClaude); ok {
		t.Fatalf("the usual window should not reach a %d-line box (%q)", len(box), why)
	}
	if ok, why := replyReady(screen, ProgramClaude, pastedWindow(text)); !ok || !pastedStart(screen, text) {
		t.Errorf("after the paste: ready %v (%q), start %v", ok, why, pastedStart(screen, text))
	}
	working := strings.Replace(screen, "⏵⏵ accept edits on", "✽ Reticulating… (esc to interrupt)", 1)
	if ok, _ := replyReady(working, ProgramClaude, pastedWindow(text)); ok {
		t.Error("a working agent was taken as ready")
	}
}
