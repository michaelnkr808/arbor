package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestSettingsDetailShowsTheEditBoxInsteadOfTheKeys(t *testing.T) {
	d := SettingsDetail{Title: "Editor", Value: "vi", Explain: "A long explanation. " + strings.Repeat("word ", 30), Keys: "↵ edits"}
	out := ansi.Strip(RenderSettingsDetail(d, 40, 14))
	if !strings.Contains(out, "Now: vi") || !strings.Contains(out, "↵ edits") {
		t.Errorf("detail:\n%s", out)
	}
	d.Input = "> typed"
	out = ansi.Strip(RenderSettingsDetail(d, 40, 14))
	if !strings.Contains(out, "> typed") || strings.Contains(out, "↵ edits") || !strings.Contains(out, "Esc cancels") {
		t.Errorf("editing detail:\n%s", out)
	}
	for _, l := range strings.Split(out, "\n") {
		if ansi.StringWidth(l) > 40 {
			t.Errorf("line too wide: %q", l)
		}
	}
}
