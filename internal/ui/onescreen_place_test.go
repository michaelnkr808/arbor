package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func placeRows(selected int) []OneRow {
	var rows []OneRow
	for i := 0; i < 20; i++ {
		rows = append(rows, OneRow{Name: fmt.Sprintf("row%02d", i), Kind: OneAgent, Selected: i == selected})
	}
	return rows
}

func lineOfRow(lines []string, name string) int {
	for i, l := range lines {
		if strings.Contains(ansi.Strip(l), name) {
			return i
		}
	}
	return -1
}

func TestOneListPlacesTheSelectedRow(t *testing.T) {
	plain := RenderOneList(OneList{Rows: placeRows(10), Width: 30, Height: 5})
	if got := lineOfRow(plain, "row10"); got != 4 {
		t.Fatalf("with no Top the selected row is on line %d, want 4 (scrolled just far enough)", got)
	}
	for place, want := range map[string]int{"top": 0, "middle": 2, "bottom": 4} {
		top := 0
		lines := RenderOneList(OneList{Rows: placeRows(10), Width: 30, Height: 5, Top: &top, Place: place})
		if got := lineOfRow(lines, "row10"); got != want {
			t.Errorf("%s: the selected row is on line %d, want %d", place, got, want)
		}
		if top != 10-want {
			t.Errorf("%s: Top written back as %d, want %d", place, top, 10-want)
		}
	}
	top := 8
	if got := lineOfRow(RenderOneList(OneList{Rows: placeRows(10), Width: 30, Height: 5, Top: &top}), "row10"); got != 2 || top != 8 {
		t.Errorf("a remembered top of 8: row10 on line %d, top %d", got, top)
	}
	if got := lineOfRow(RenderOneList(OneList{Rows: placeRows(2), Width: 30, Height: 5, Top: &top}), "row02"); got != 0 || top != 2 {
		t.Errorf("a row above the remembered top: on line %d, top %d; want 0 and 2", got, top)
	}
	top = 0
	if got := lineOfRow(RenderOneList(OneList{Rows: placeRows(19), Width: 30, Height: 5, Top: &top, Place: "top"}), "row19"); got != 0 {
		t.Errorf("zt on the last row: on line %d, want 0", got)
	}
}
