package agentsview

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestUndoPreviewStripKeepsTheCountsOnTheNarrowestPane(t *testing.T) {
	widths := []int{40, 46, 47, 62, 80}
	days := []time.Time{
		time.Date(2026, time.May, 1, 9, 5, 0, 0, time.UTC),
		time.Date(2026, time.September, 30, 23, 59, 0, 0, time.UTC),
		time.Date(2026, time.December, 21, 10, 7, 0, 0, time.UTC),
		time.Date(2027, time.January, 4, 0, 0, 0, 0, time.UTC),
	}
	for _, narrowest := range widths {
		for _, day := range days {
			words := fmt.Sprintf("of an agent's turn 12 (%s to %s)", day.Format("Jan 2 15:04"), day.Add(7*time.Minute).Format("Jan 2 15:04"))
			for _, roll := range []bool{false, true} {
				for _, pos := range []int{0, 4, 12, 123} {
					strip := undoStrip(roll, pos, 12, 3, 4, 5)
					pane := ui.DrawDiffPane(ui.DiffPane{
						Title: "Diff: agent", Against: "the folder's changes " + words, Turn: strip,
						Files: []ui.DiffFile{{Path: "a.go", Added: 1, Deleted: 1}},
						Width: narrowest, Height: 30,
					})
					text := ansi.Strip(pane.Text)
					for _, want := range []string{"12 restored", "3 deleted", "4 recreated", "5 refused"} {
						if !strings.Contains(text, want) {
							t.Errorf("w%d %s roll %v pos %d lacks %q:\n%s", narrowest, day.Format("Jan 2 15:04"), roll, pos, want, text)
						}
					}
				}
			}
		}
	}
}
