package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The detail is exactly the pane's size, wraps the recap, marks a stale one,
// and ends on the key line, whatever the height.
func TestRenderOneDetailFitsAndMarksStale(t *testing.T) {
	d := OneDetail{Name: "needy", Recap: strings.Repeat("word ", 40), RecapAge: "3h", Stale: true,
		In: []OneDetailLine{{Text: "← from a: b", Age: "5m"}}, Out: []OneDetailLine{{Text: "→ to c: d", Age: "2m"}}}
	for _, h := range []int{3, 8, 30} {
		out := RenderOneDetail(d, 40, h)
		if len(out) != h {
			t.Fatalf("height %d: %d lines", h, len(out))
		}
		for _, l := range out {
			if ansi.StringWidth(l) != 40 {
				t.Errorf("height %d: a line is %d wide", h, ansi.StringWidth(l))
			}
		}
		if !strings.Contains(ansi.Strip(out[h-1]), "↵ open it") {
			t.Errorf("height %d: last line %q", h, ansi.Strip(out[h-1]))
		}
	}
	if s := ansi.Strip(strings.Join(RenderOneDetail(d, 60, 30), "\n")); !strings.Contains(s, "stale") {
		t.Errorf("a stale recap is not marked:\n%s", s)
	}
}
