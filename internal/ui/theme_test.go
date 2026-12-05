package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestThemeBoxShape(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(old)
	out := ThemeBox([]string{"abcdef", "ghijkl"}, 6, "hi", true)
	rows := strings.Split(ansi.Strip(out), "\n")
	if len(rows) != 4 || !strings.HasPrefix(rows[0], "╭ hi") {
		t.Fatalf("box = %q", rows)
	}
	for _, r := range rows {
		if ansi.StringWidth(r) != 8 {
			t.Errorf("row %q is not 8 wide", r)
		}
	}
	if out == ThemeBox([]string{"abcdef", "ghijkl"}, 6, "hi", false) {
		t.Error("focused and unfocused boxes look the same")
	}
}

func TestThemeRowAndHint(t *testing.T) {
	r := ThemeRow("name", 12, true)
	if ansi.StringWidth(r) != 12 || !strings.HasPrefix(ansi.Strip(r), "▎name") {
		t.Errorf("selected row = %q", ansi.Strip(r))
	}
	if p := ansi.Strip(ThemeRow("name", 12, false)); p != " name       " {
		t.Errorf("plain row = %q", p)
	}
	h := ThemeHint(30, Hints("Esc back", "j/k move"))
	if ansi.Strip(h) != " Esc back   j/k move          " {
		t.Errorf("hint = %q", ansi.Strip(h))
	}
}

func TestThemeBaseKeepsTheThemeUnderEveryReset(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(old)
	in := DimStyle.Render("dim") + " plain\n\x1b[1mbold\x1b[0m tail"
	out := ThemeBase(in, 12)
	if got := ansi.Strip(out); got != "dim plain   \nbold tail   " {
		t.Fatalf("text = %q", got)
	}
	bg := strings.TrimSuffix(strings.TrimPrefix(sgrOpen(lipgloss.NewStyle().Background(ThemeBG)), "\x1b["), "m")
	for i, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, bg) {
			t.Errorf("line %d has no theme background: %q", i, line)
		}
		if !strings.HasSuffix(line, "\x1b[0m") {
			t.Errorf("line %d does not end with a reset: %q", i, line)
		}
	}
	// no colours at all (tests, pipes): the text is left alone
	lipgloss.SetColorProfile(termenv.Ascii)
	if ThemeBase(in, 12) != in {
		t.Error("ThemeBase changed text on a terminal without colour")
	}
}

func TestPaintLinePutsTheThemeBackAfterEveryKindOfReset(t *testing.T) {
	open := "<theme>"
	got := paintLine("a\x1b[0mb\x1b[mc", 6, open)
	want := open + "a\x1b[0m" + open + "b\x1b[m" + open + "c   \x1b[0m"
	if got != want {
		t.Errorf("paintLine = %q, want %q", got, want)
	}
	if got := paintLine("ab", 4, ""); got != "ab  " {
		t.Errorf("without colour = %q, want the text padded", got)
	}
}

func TestNewHintSplitsTheKeyFromWhatItDoes(t *testing.T) {
	h := NewHint("  ↵   open   or close the workers ")
	if h.Key != "↵" || h.Action != "open or close the workers" {
		t.Errorf("hint = %+v", h)
	}
	if got := h.Text(); got != "↵ open or close the workers" {
		t.Errorf("Text = %q", got)
	}
	if got := NewHint("Esc"); got.Key != "Esc" || got.Action != "" || got.Text() != "Esc" {
		t.Errorf("a hint with no action = %+v", got)
	}
	if got := NewHint(""); got != (Hint{}) {
		t.Errorf("an empty hint = %+v", got)
	}
}
