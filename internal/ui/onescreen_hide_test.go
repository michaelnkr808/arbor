package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// With summaries hidden every agent is exactly one line, the selected one
// included, and the selected row is still on screen in a list that scrolls.
func TestHiddenSummariesGiveOneLinePerAgent(t *testing.T) {
	rows := catchRows(10)
	rows[0].Catch = "→ to lab-b-experiment: Run the three seed sweep"
	rows[1].Catch = "recap: Waiting on your OK for the migration"
	for i := range rows {
		rows[i].Name = "agent-" + string(rune('a'+i))
	}
	text := func(lines []string) string { return ansi.Strip(strings.Join(lines, "\n")) }
	for sel := 0; sel < len(rows); sel++ {
		for i := range rows {
			rows[i].Selected, rows[i].Under = i == sel, ""
		}
		rows[sel].Under = "the last thing it said"
		// Tall enough for every row: no scrolling, one line each.
		out := text(RenderOneList(OneList{Rows: rows, Width: 40, Height: len(rows), HideSummaries: true}))
		for _, bad := range []string{"← from", "→ to", "recap", "the last thing"} {
			if strings.Contains(out, bad) {
				t.Fatalf("selected %d: %q is still drawn:\n%s", sel, bad, out)
			}
		}
		for i := range rows {
			if strings.Count(out, rows[i].Name) != 1 {
				t.Fatalf("selected %d: %s is not on exactly one line:\n%s", sel, rows[i].Name, out)
			}
		}
		// Shown, the same list needs more lines than it has, so it differs.
		if shown := text(RenderOneList(OneList{Rows: rows, Width: 40, Height: len(rows)})); !strings.Contains(shown, "the last thing") {
			t.Fatalf("selected %d: shown lost the last-said line", sel)
		}
		// Short list that scrolls: the selected row stays on screen, hidden or not.
		for _, hide := range []bool{false, true} {
			short := text(RenderOneList(OneList{Rows: rows, Width: 40, Height: 4, HideSummaries: hide}))
			if !strings.Contains(short, rows[sel].Name) {
				t.Fatalf("selected %d (hide %v): the selected row is off screen:\n%s", sel, hide, short)
			}
		}
	}
}
