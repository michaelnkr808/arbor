package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func rowAtRows(selected int) []OneRow {
	var rows []OneRow
	for p := range 3 {
		rows = append(rows, OneRow{Kind: OneProject, Name: fmt.Sprintf("proj%d", p), Level: p % 2})
		for a := range 4 {
			rows = append(rows, OneRow{Kind: OneAgent, Name: fmt.Sprintf("agent%d%d", p, a), Level: p % 2, Depth: a % 2,
				Catch: fmt.Sprintf("catch%d%d", p, a), Under: fmt.Sprintf("under%d%d", p, a)})
		}
		rows = append(rows, OneRow{Kind: OneBlank})
	}
	rows[selected].Selected = true
	return rows
}

func TestOneListRowAtNamesTheRowEveryDrawnLineBelongsTo(t *testing.T) {
	for _, height := range []int{3, 8, 20, 60} {
		for _, hide := range []bool{false, true} {
			for selected := range 18 {
				l := OneList{Rows: rowAtRows(selected), Width: 40, Height: height, HideSummaries: hide}
				drawn := RenderOneList(l)
				for line, text := range drawn {
					text = ansi.Strip(text)
					at := OneListRowAt(l, line)
					if at < 0 {
						if strings.TrimSpace(text) != "" {
							t.Fatalf("height %d selected %d: line %d %q is drawn but names no row", height, selected, line, text)
						}
						continue
					}
					r := l.Rows[at]
					if r.Kind == OneBlank {
						continue
					}
					suffix := strings.TrimPrefix(r.Name, "agent")
					suffix = strings.TrimPrefix(suffix, "proj")
					if !strings.Contains(text, suffix) {
						t.Fatalf("height %d selected %d: line %d %q is said to be row %d (%s)", height, selected, line, text, at, r.Name)
					}
				}
			}
		}
	}
}

func TestOneScreenRowAtCountsTheBoxAndTheBottomLine(t *testing.T) {
	s := OneScreen{Rows: rowAtRows(1), Width: 100, Height: 30, ListWidth: 40, Bottom: "a notice\nthe keys", Float: 1}
	screen := strings.Split(ansi.Strip(RenderOneScreen(s)), "\n")
	for y, line := range screen {
		for _, x := range []int{0, 1, 20, 38, 39, 60} {
			at := OneScreenRowAt(s, x, y)
			if at < 0 {
				continue
			}
			if x == 0 || x >= 39 || y == 0 || y >= len(screen)-2 {
				t.Fatalf("cell %d,%d (%q) is outside the list but names row %d", x, y, line, at)
			}
			r := s.Rows[at]
			if r.Kind != OneBlank && !strings.Contains(line, strings.TrimPrefix(strings.TrimPrefix(r.Name, "agent"), "proj")) {
				t.Fatalf("cell %d,%d (%q) is said to be %s", x, y, line, r.Name)
			}
		}
	}
	s.Panel = func(w, h int) string { return "panel" }
	s.ListWidth = 0
	if at := OneScreenRowAt(s, 5, 2); at != -1 {
		t.Fatalf("a panel over the list still gives row %d", at)
	}
}
