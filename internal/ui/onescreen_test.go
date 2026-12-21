package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Names are cut by display columns, so wide characters (CJK, emoji) never make
// a row wider than asked, and the state word at the right survives.
func TestMiddleCutCountsColumnsNotRunes(t *testing.T) {
	for _, name := range []string{"エンコーダー実験スイープ検証用の長い名前", "sweep-🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀-batch", "encoder-with-a-really-long-name-sweep"} {
		for width := 1; width <= 30; width++ {
			if got := MiddleCut(name, width); ansi.StringWidth(got) > width {
				t.Errorf("MiddleCut(%q, %d) = %q is %d columns", name, width, got, ansi.StringWidth(got))
			}
		}
	}
	if got := MiddleCut("encoder-with-a-really-long-name-sweep", 13); got != "encoder…sweep" && !strings.HasPrefix(got, "encode") || !strings.HasSuffix(got, "sweep") {
		t.Errorf("a plain name keeps both ends: %q", got)
	}
	row := OneRow{Kind: OneAgent, Letter: "F", Name: "エンコーダー実験スイープ検証用の長い名前", State: "asks", Class: OneNeedsYou}
	line := ansi.Strip(renderOneRow(row, 28))
	if ansi.StringWidth(line) != 28 || !strings.HasSuffix(strings.TrimRight(line, " "), "asks") {
		t.Errorf("a wide name pushed the state word out: %q (%d columns)", line, ansi.StringWidth(line))
	}
	pinned := OneRow{Kind: OneAgent, Letter: "F", Name: "🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀", Where: "プロジェクト名前", Class: OneNeedsYou}
	line = ansi.Strip(renderOneRow(pinned, 28))
	if ansi.StringWidth(line) != 28 || !strings.Contains(line, "…") {
		t.Errorf("a pinned row with wide characters is %d columns: %q", ansi.StringWidth(line), line)
	}
}

// At tiny heights the selected row is always in view.
func TestSelectedRowStaysInViewAtTinyHeights(t *testing.T) {
	var rows []OneRow
	for i := 0; i < 12; i++ {
		rows = append(rows, OneRow{Kind: OneAgent, Name: "agent-" + string(rune('a'+i)), State: "idle"})
	}
	for _, selected := range []int{0, 5, 11} {
		for height := 1; height <= 4; height++ {
			rs := append([]OneRow(nil), rows...)
			rs[selected].Selected = true
			rs[selected].Under = "its last message"
			out := RenderOneList(OneList{Rows: rs, Width: 30, Height: height})
			if len(out) != height {
				t.Fatalf("height %d: %d lines", height, len(out))
			}
			found := false
			for _, l := range out {
				if strings.Contains(ansi.Strip(l), rs[selected].Name) {
					found = true
				}
			}
			if !found {
				t.Errorf("selected %d at height %d is scrolled out:\n%s", selected, height, ansi.Strip(strings.Join(out, "\n")))
			}
		}
	}
}

// A failed agent's row has the dot of an ended agent, in the colour of a
// failure (not the idle circle of one that still runs).
func TestAFailedRowHasTheEndedDot(t *testing.T) {
	if dot, c := dotFor(OneIdle, "failed"); dot != "·" || c != ThemeKilled {
		t.Errorf("failed: %q %v", dot, c)
	}
	if dot, c := dotFor(OneIdle, "done"); dot != "·" || c != ThemeDim {
		t.Errorf("done: %q %v", dot, c)
	}
	if dot, _ := dotFor(OneIdle, "idle"); dot != "○" {
		t.Errorf("idle: %q", dot)
	}
}
