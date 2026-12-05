package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The colour of a context size: dim below the wrap-up size, amber at it,
// needs-you orange at the close size.
func TestContextToneThresholds(t *testing.T) {
	cases := []struct {
		tokens int
		want   string
	}{
		{0, string(ThemeDim)},
		{149_999, string(ThemeDim)},
		{150_000, string(ThemeAccent)},
		{249_999, string(ThemeAccent)},
		{250_000, string(ThemeNeeds)},
		{900_000, string(ThemeNeeds)},
	}
	for _, c := range cases {
		if got := string(ContextTone(c.tokens, 150_000, 250_000)); got != c.want {
			t.Errorf("ContextTone(%d) = %s, want %s", c.tokens, got, c.want)
		}
	}
}

// The size sits just before the state word, and a narrow row drops it before it
// cuts the name.
func TestRowShowsContextBeforeStateAndCutsItFirst(t *testing.T) {
	row := OneRow{Kind: OneAgent, Letter: "F", Name: "encoder-sweep", State: "work", Class: OneWorking, Context: "237k", ContextTone: ThemeAccent}
	wide := ansi.Strip(renderOneRow(row, 40))
	if !strings.HasSuffix(strings.TrimRight(wide, " "), "237k work") || !strings.Contains(wide, "encoder-sweep") {
		t.Errorf("wide row = %q", wide)
	}
	for width := 20; width <= 40; width++ {
		line := ansi.Strip(renderOneRow(row, width))
		if ansi.StringWidth(line) != width {
			t.Errorf("width %d: row is %d columns: %q", width, ansi.StringWidth(line), line)
		}
		if strings.Contains(line, "237k") && !strings.Contains(line, "encoder-sweep") {
			t.Errorf("width %d: the size stayed but the name was cut: %q", width, line)
		}
	}
	narrow := ansi.Strip(renderOneRow(row, 25))
	if strings.Contains(narrow, "237k") || !strings.Contains(narrow, "encoder-sweep") || !strings.HasSuffix(strings.TrimRight(narrow, " "), "work") {
		t.Errorf("narrow row = %q: the size should be cut first, name and state kept", narrow)
	}
	none := row
	none.Context = ""
	if line := ansi.Strip(renderOneRow(none, 40)); strings.Contains(line, "k work") {
		t.Errorf("a row with no size shows one: %q", line)
	}
}
