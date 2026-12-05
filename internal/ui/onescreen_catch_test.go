package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func catchRows(n int) []OneRow {
	var rows []OneRow
	for i := 0; i < n; i++ {
		rows = append(rows, OneRow{Kind: OneAgent, Letter: string(rune('F' + i)), Name: "agent-" + string(rune('a'+i)), State: "idle",
			Catch: "← from lab-a-planning: a summary that is much longer than the row can hold", CatchAge: "5m"})
	}
	return rows
}

// The line is cut to the row's width, never wraps, and keeps its age.
func TestCatchLineIsCutToTheWidthAndKeepsItsAge(t *testing.T) {
	for _, width := range []int{12, 20, 28, 40} {
		line := ansi.Strip(renderOneCatch(catchRows(1)[0], width))
		if ansi.StringWidth(line) != width {
			t.Errorf("width %d: the line is %d columns: %q", width, ansi.StringWidth(line), line)
		}
	}
	line := strings.TrimRight(ansi.Strip(renderOneCatch(catchRows(1)[0], 40)), " ")
	if !strings.HasSuffix(line, "… · 5m") || !strings.Contains(line, "← from lab-a") {
		t.Errorf("cut line = %q", line)
	}
}

// Under every agent when they all fit; otherwise only under the selected one.
func TestCatchLinesRoomyAndTight(t *testing.T) {
	rows := catchRows(3)
	rows[1].Selected = true
	roomy := RenderOneList(OneList{Rows: rows, Width: 40, Height: 8})
	tight := RenderOneList(OneList{Rows: rows, Width: 40, Height: 5})
	count := func(lines []string) int { return strings.Count(ansi.Strip(strings.Join(lines, "\n")), "← from") }
	if got := count(roomy); got != 3 {
		t.Errorf("roomy: %d catch-up lines, want 3", got)
	}
	if got := count(tight); got != 1 {
		t.Errorf("tight: %d catch-up lines, want 1 (the selected row's)", got)
	}
	if !strings.Contains(ansi.Strip(strings.Join(tight, "\n")), "agent-b") {
		t.Errorf("tight: the selected row is not in view:\n%s", ansi.Strip(strings.Join(tight, "\n")))
	}
	// Even a one-line list shows the selected row, not its line.
	one := RenderOneList(OneList{Rows: rows, Width: 40, Height: 1})
	if !strings.Contains(ansi.Strip(one[0]), "agent-b") {
		t.Errorf("one line: %q", ansi.Strip(one[0]))
	}
}

// The line is drawn in the theme's dim colour, so it follows the palette: a
// light terminal theme gets its own dim, and it stays readable on its background.
func TestCatchLineFollowsThePalette(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(profile)
	was := CurrentPalette()
	defer ApplyTheme(was)
	light, err := LoadKittyPalette("testdata/kitty-solarized-light.conf")
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]Palette{"dark": ArborPalette, "light": light} {
		ApplyTheme(p)
		raw := renderOneCatch(catchRows(1)[0], 40)
		want := ThemeOn(ThemeDim).Render("x")
		prefix := want[:strings.Index(want, "x")]
		if prefix == "" || !strings.HasPrefix(raw, prefix) {
			t.Errorf("%s: the catch-up line is not in the dim style: %q", name, raw)
		}
		if got := contrast(mustHex(t, string(p.Dim)), mustHex(t, string(p.BG))); got < minDimContrast {
			t.Errorf("%s: dim on the background has contrast %.2f", name, got)
		}
	}
}
