package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A line that starts with a tab (any Go code) is drawn with the tab as
// spaces and fits the pane, with and without the notes' gutter, so no row
// runs past the pane and leaves old rows (and a second cursor mark) behind.
func TestDiffPaneDrawsTabsAsSpacesWithinItsWidth(t *testing.T) {
	text := "@@ -1,3 +1,3 @@\n \tif x {\n-\t\treturn 1\n+\t\treturn 2 // " + strings.Repeat("long ", 6) + "\n \t}"
	lines := strings.Split(text, "\n")
	for _, gutter := range []bool{false, true} {
		p := DiffPane{Title: "Diff: a", Against: "against HEAD", Files: []DiffFile{{Path: "a.go", Added: 1, Deleted: 1}}, Text: text, Width: 30, Height: 40, Cursor: -1, SelFrom: -1}
		if gutter {
			p.Gutter = make([]DiffGutter, len(lines))
			p.Gutter[1].Num, p.Gutter[2].Num = "1", "2"
			p.Cursor = 1
		}
		drawn := ansi.Strip(DrawDiffPane(p).Text)
		if strings.Contains(drawn, "\t") {
			t.Errorf("gutter %v: a tab is drawn:\n%s", gutter, drawn)
		}
		for _, row := range strings.Split(drawn, "\n") {
			if w := ansi.StringWidth(row); w > 30 {
				t.Errorf("gutter %v: row %q is %d wide, the pane 30", gutter, row, w)
			}
		}
		if !strings.Contains(drawn, "    if x {") {
			t.Errorf("gutter %v: the tab is not four columns:\n%s", gutter, drawn)
		}
		if n := strings.Count(drawn, "▸"); gutter && n != 1 {
			t.Errorf("%d cursor marks:\n%s", n, drawn)
		}
	}
	if got := ExpandTabs("a\tb\n\tc"); got != "a   b\n    c" {
		t.Errorf("ExpandTabs = %q", got)
	}
}
