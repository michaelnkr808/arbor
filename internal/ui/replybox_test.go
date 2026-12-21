package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func plainRows(rows []string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = strings.TrimRight(ansi.Strip(r), " ")
	}
	return out
}

// The box: "> " before its first row, two spaces before the others, lines
// wrapped at spaces within the width, and no row wider than the box.
func TestRenderReplyBoxWrapsWithinItsWidth(t *testing.T) {
	rows, top, _ := RenderReplyBox(ReplyBox{Text: "hello", Row: 0, Col: 5}, 20)
	if got := plainRows(rows); len(got) != 1 || got[0] != "> hello" || top != 0 {
		t.Errorf("one line: %q top %d", got, top)
	}
	text := "alpha beta gamma delta epsilon zeta\nsecond line"
	rows, _, _ = RenderReplyBox(ReplyBox{Text: text, Row: 1, Col: 11}, 16)
	got := plainRows(rows)
	want := []string{"> alpha beta", "  gamma delta", "  epsilon zeta", "  second line"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("wrapped: %q, want %q", got, want)
	}
	for _, r := range rows {
		if w := ansi.StringWidth(r); w > 16 {
			t.Errorf("a row is %d columns wide: %q", w, ansi.Strip(r))
		}
	}
	rows, _, _ = RenderReplyBox(ReplyBox{Text: strings.Repeat("日本", 10), Row: 0, Col: 0}, 12)
	for _, r := range rows {
		if w := ansi.StringWidth(r); w > 12 {
			t.Errorf("a row of wide characters is %d columns: %q", w, ansi.Strip(r))
		}
	}
}

// The box shows at most ReplyBoxRows rows, scrolled to the cursor's row, and
// never keeps a scroll the text no longer needs.
func TestRenderReplyBoxScrollsToTheCursor(t *testing.T) {
	var lines []string
	for i := 0; i < 20; i++ {
		lines = append(lines, "line"+string(rune('a'+i)))
	}
	text := strings.Join(lines, "\n")
	rows, top, total := RenderReplyBox(ReplyBox{Text: text, Row: 19, Col: 5}, 30)
	got := plainRows(rows)
	if len(got) != ReplyBoxRows || top != 12 || total != 20 || got[len(got)-1] != "  linet" {
		t.Errorf("cursor at the end: top %d of %d rows %q", top, total, got)
	}
	rows, top, _ = RenderReplyBox(ReplyBox{Text: text, Row: 2, Col: 0, Top: top}, 30)
	if got := plainRows(rows); top != 2 || got[0] != "  linec" {
		t.Errorf("cursor moved up to line 3: top %d rows %q", top, got)
	}
	rows, top, _ = RenderReplyBox(ReplyBox{Text: text, Row: 5, Col: 0, Top: 2}, 30)
	if top != 2 {
		t.Errorf("a cursor in sight moved the scroll to %d", top)
	}
	rows, top, _ = RenderReplyBox(ReplyBox{Text: "a\nb\nc", Row: 2, Col: 1, Top: 9}, 30)
	if got := plainRows(rows); top != 0 || len(got) != 3 || got[0] != "> a" {
		t.Errorf("a short text after a long one: top %d rows %q", top, got)
	}
}

// Wherever the cursor is, the row reads the same (the cursor is a colour on
// its character, or a space after the last one); at the end of a full row it
// is at the start of the next, as the editor puts it.
func TestRenderReplyBoxCursorKeepsTheText(t *testing.T) {
	for _, col := range []int{0, 2, 5} {
		rows, _, _ := RenderReplyBox(ReplyBox{Text: "hello", Col: col}, 20)
		if got := strings.TrimRight(ansi.Strip(rows[0]), " "); got != "> hello" {
			t.Errorf("col %d: %q", col, got)
		}
	}
	row, col := cursorIn([][]rune{[]rune("abcd "), []rune("ef ")}, 5)
	if row != 1 || col != 0 {
		t.Errorf("at the end of a full row the cursor is at (%d, %d), want the next row's start", row, col)
	}
}
