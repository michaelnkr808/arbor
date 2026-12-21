package ui

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The faint word after a name (a record of a program Arbor does not know),
// drawn at three widths and saved under testdata/: in full when the row has
// room, cut with "…" when it is narrow, left out before the name is cut.
// ONESCREEN_MARK_GOLDEN=1 rewrites the files.
func TestOneRowMarkGoldens(t *testing.T) {
	rows := []OneRow{
		{Kind: OneProject, Name: "alpha"},
		{Kind: OneAgent, Letter: "a", Name: "solo", State: "paused", Class: OneIdle, Depth: 1, Mark: "zzz · unknown program"},
		{Kind: OneAgent, Letter: "b", Name: "boss", State: "paused", Class: OneIdle, Depth: 1},
		{Kind: OneAgent, Letter: "c", Name: "encoder-with-a-long-name", State: "paused", Class: OneIdle, Depth: 1, Mark: "zzz · unknown program", Lead: true},
	}
	for _, w := range []int{60, 34, 24} {
		lines := RenderOneList(OneList{Rows: rows, Width: w, Height: len(rows)})
		for i, l := range lines {
			lines[i] = strings.TrimRight(ansi.Strip(l), " ")
			if ansi.StringWidth(ansi.Strip(l)) > w {
				t.Errorf("width %d: row %d is %d wide", w, i, ansi.StringWidth(ansi.Strip(l)))
			}
		}
		screen := strings.Join(lines, "\n")
		golden := "testdata/onescreen_mark_" + strconv.Itoa(w) + ".txt"
		if os.Getenv("ONESCREEN_MARK_GOLDEN") != "" {
			if err := os.WriteFile(golden, []byte(screen+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Fatalf("%v (ONESCREEN_MARK_GOLDEN=1 writes it)", err)
		}
		if string(want) != screen+"\n" {
			t.Errorf("width %d differs from %s:\n%s", w, golden, screen)
		}
		if strings.Contains(lines[2], "unknown") {
			t.Errorf("width %d: a row with no mark shows one: %q", w, lines[2])
		}
		if !strings.Contains(lines[1], "solo") || (w >= 34 && !strings.Contains(lines[1], "solo zzz")) {
			t.Errorf("width %d: the marked row lost its name or its word: %q", w, lines[1])
		}
	}
}
