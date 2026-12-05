package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// The inbox count at the end of the list's title is drawn in the needs-you
// colour while it is more than 0, and dim at 0; the narrow title keeps it.
func TestInboxCountInTheTitle(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	needs := ThemeOn(ThemeNeeds).Render("inbox 3")
	if got := styleTitle(" arbor · 3 agents · inbox 3 "); !strings.Contains(got, needs) {
		t.Errorf("a count of 3 is not in the needs-you colour: %q", got)
	}
	if got := styleTitle(" arbor · inbox 0 "); strings.Contains(got, ThemeOn(ThemeNeeds).Render("inbox 0")) || !strings.Contains(got, "inbox 0") {
		t.Errorf("a count of 0 is not dim: %q", got)
	}
	s := OneScreen{Title: "arbor · 4 projects · 9 agents · inbox 3", ShortTitle: "arbor · 9 agents · inbox 3", TinyTitle: "arbor · inbox 3"}
	if title, _ := listBoxTop(s, 30); title != "arbor · inbox 3" {
		t.Errorf("a 30 column list's title: %q", title)
	}
	s.Usage = []string{"Claude 42% · Codex 3%", "42% · 3%"}
	if title, fig := listBoxTop(s, 30); title != "arbor · inbox 3" || fig != "42% · 3%" {
		t.Errorf("with a figure: %q %q", title, fig)
	}
}
