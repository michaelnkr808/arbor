package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func drawnBox(n pipeline.TeamNode, w, h int) []string {
	L := &teamLayout{c: newFlowCanvas(w, h), now: teamNow}
	L.drawNode(n, nodeBox{w: w, h: h})
	return stripAll(L.c.lines())
}

func boxRow(t *testing.T, lines []string, row, w int) string {
	t.Helper()
	l := lines[row]
	if ansi.StringWidth(l) != w || !strings.HasPrefix(l, "│ ") && !strings.HasPrefix(l, "┆ ") {
		t.Fatalf("row %d is not a box row of width %d: %q in\n%s", row, w, l, strings.Join(lines, "\n"))
	}
	return ansi.Cut(l, 2, w-2)
}

func TestBoxAgeSitsAtTheRightEdge(t *testing.T) {
	since := teamNow.Add(-2 * time.Minute)
	kinds := []pipeline.NodeKind{pipeline.NodeLead, pipeline.NodeSpecialist, pipeline.NodeAgent, pipeline.NodeWorker}
	cases := []struct {
		what  string
		words string
		line  string
		w, h  int
		want  string
	}{
		{"normal", "idle", "", 20, 4, "idle          2m"},
		{"longer words", "asks you", "", 20, 4, "asks you      2m"},
		{"outside text is squeezed", "idle\n\t  now", "", 20, 4, "idle now      2m"},
		{"room for one space", "working", "", 14, 4, "working 2m"},
		{"too narrow for both", "working", "", 13, 4, "working  "},
		{"wide characters", "待機中", "", 20, 4, "待機中        2m"},
		{"one row with more text than fits", "idle", "first second third fourth fifth", 20, 3, "idle          2m"},
	}
	for _, k := range kinds {
		for _, tc := range cases {
			n := pipeline.TeamNode{ID: "n", Kind: k, Name: "a", Words: tc.words, Line: tc.line, Since: since, Running: true}
			if got := boxRow(t, drawnBox(n, tc.w, tc.h), 1, tc.w); got != tc.want {
				t.Errorf("kind %v, %s: got %q, want %q", k, tc.what, got, tc.want)
			}
		}
	}
}
