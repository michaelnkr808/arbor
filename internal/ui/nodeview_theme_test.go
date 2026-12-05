package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func withColour(t *testing.T) {
	t.Helper()
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
}

func TestPaintPaneIsExactlyTheSizeAndKeepsTheBackground(t *testing.T) {
	withColour(t)
	styled := lipgloss.NewStyle().Foreground(ThemeDone).Render("ok") + " tail"
	out := PaintPane(styled+"\nshort\nthis line is far too long to fit", 12, 5)
	lines := strings.Split(out, "\n")
	if len(lines) != 5 {
		t.Fatalf("got %d lines, want 5", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 12 {
			t.Errorf("line %d is %d wide: %q", i, w, l)
		}
	}
	// the colour after the styled word's reset must put the background back
	bg := lipgloss.NewStyle().Background(ThemeBG).Render("x")
	bg = bg[:strings.Index(bg, "x")]
	if !strings.Contains(lines[0], "\x1b[0m"+bg) && !strings.Contains(lines[0], "\x1b[0m\x1b[") {
		t.Errorf("background not restored after a reset: %q", lines[0])
	}
}
