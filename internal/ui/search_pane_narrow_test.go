package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestSearchRowKeepsTheMatchInSightWhenNarrow(t *testing.T) {
	text := strings.Repeat("filler words before ", 8) + "the lantern glows" + strings.Repeat(" and more after", 6)
	start := len([]rune(text[:strings.Index(text, "lantern")]))
	for _, w := range []int{30, 45, 60, 69} {
		v := SearchView{Rows: []SearchRow{{Project: "garden", Agent: "planner", When: "now", Who: "you", Text: text,
			Marks: []SearchMark{{start, start + 7}}}}, Selected: 0}
		lines := RenderSearch(v, w, 8)
		body := ansi.Strip(lines[len(lines)-1])
		if !strings.Contains(body, "lantern") {
			t.Errorf("width %d: the matched word is off the line: %q", w, body)
		}
		if ansi.StringWidth(lines[len(lines)-1]) != w {
			t.Errorf("width %d: the line is %d wide", w, ansi.StringWidth(lines[len(lines)-1]))
		}
	}
}

func TestSearchRowLongMatchStartsAtTheMatch(t *testing.T) {
	text := strings.Repeat("x ", 50) + strings.Repeat("q", 80)
	v := SearchView{Rows: []SearchRow{{Project: "p", Agent: "a", When: "now", Who: "you", Text: text,
		Marks: []SearchMark{{100, 180}}}}, Selected: 0}
	lines := RenderSearch(v, 40, 8)
	if body := ansi.Strip(lines[len(lines)-1]); !strings.Contains(body, "qqqqqqqqqq") {
		t.Errorf("a match longer than the line is not shown: %q", body)
	}
}
