package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestInboxWelcomeHintsAreWholeAtEightyColumns(t *testing.T) {
	inner := 30
	text := ansi.Strip(strings.Join(RenderOneWelcome(inner, 20, true), "\n"))
	if strings.Contains(text, "…") {
		t.Errorf("a hint was cut:\n%s", text)
	}
	joined := strings.Join(strings.Fields(text), " ")
	for _, k := range OneWelcomeKeys(true) {
		if !strings.Contains(joined, strings.Join(strings.Fields(k.Does), " ")) {
			t.Errorf("hint %q is not whole in:\n%s", k.Does, text)
		}
	}
}
