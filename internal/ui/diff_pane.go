package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// This file draws the diff mode of the right pane: the changed
// files with their +/- counts, then the diff, scrollable. The agents view
// decides what goes in; this only lays it out.

// DiffFile is one changed file in the list at the top of the diff pane.
type DiffFile struct {
	Path    string
	Added   int
	Deleted int
	Binary  bool // counts are not available
}

// DiffPane is everything the diff pane needs.
type DiffPane struct {
	Title    string     // "Diff: agent name"
	Against  string     // "against the fork point (abc1234)"
	Turn     string     // the strip of a turn: "turn 7 of 12 · 14:02 to 14:09 · 3 files +40 -12 · only fa"
	After    []string   // dim lines under the file list (what was not captured, what Arbor can't see)
	Dim      bool       // the header is drawn dim (a gap entry)
	Files    []DiffFile // changed files
	FilesCut bool       // more files changed than are listed
	Text     string     // the diff (already free of control characters)
	Cut      bool       // the diff was cut at the size cap
	Note     string     // "Reading the diff..." or the reason it failed; replaces the body
	Scroll   int        // first body line shown
	Width    int
	Height   int

	// Notes on lines of the diff (agentsview/diff_notes.go). All of them are
	// empty when the agent has no notes and the diff does not have the keys,
	// and the pane then looks as it always did.
	//
	// Keys replaces the line of keys under the title ("" keeps the usual one).
	Keys string
	// Gutter is one entry per line of Text (split at "\n" after the last
	// line break is trimmed), drawn in two columns before the line: the
	// line cursor or the selected range, then a note's mark, then the
	// line's number when Num is set. nil draws no gutter.
	Gutter []DiffGutter
	// Cursor is the line (an index into Text's lines) the line cursor is on,
	// -1 for none; SelFrom and SelTo (inclusive) the range being picked,
	// SelFrom -1 for none. Follow keeps the cursor's line in sight.
	Cursor         int
	SelFrom, SelTo int
	Follow         bool
	// Box are rows drawn at the bottom of the pane (the note box), above
	// Footer, the pane's last row.
	Box    []string
	Footer string
}

// DiffGutter is what the gutter shows before one line of a diff.
type DiffGutter struct {
	Mark string // a note's mark ("•", or "!" when the code changed since), "" for none
	Num  string // the line's number, "" for none
}

// DiffDrawn is what DrawDiffPane drew.
type DiffDrawn struct {
	Text   string
	Scroll int // the scroll it used (the caller's, kept inside the body)
	// FirstLine is the first line of Text whose first row is in sight, -1
	// when none is.
	FirstLine int
}

// DiffCapNote is the line shown when a diff was cut at the size cap.
const DiffCapNote = "The diff is longer than Arbor shows, so it stops here. Run git diff in the worktree for the rest."

// RenderDiffPane draws the pane and returns the scroll it actually used (the
// caller's scroll, kept inside the body).
func RenderDiffPane(d DiffPane) (string, int) {
	r := DrawDiffPane(d)
	return r.Text, r.Scroll
}

// diffCursorStyle draws the line under the line cursor and the range being
// picked.
var diffCursorStyle = lipgloss.NewStyle().Reverse(true)

func wrapStrip(strip string, width int) []string {
	if ansi.StringWidth(strip) <= width {
		return []string{strip}
	}
	var lines []string
	cur := ""
	for _, part := range strings.Split(strip, " · ") {
		switch {
		case cur == "":
			cur = part
		case ansi.StringWidth(cur)+3+ansi.StringWidth(part) <= width:
			cur += " · " + part
		default:
			lines = append(lines, cur)
			cur = part
		}
	}
	lines = append(lines, cur)
	var out []string
	for _, l := range lines {
		out = append(out, strings.Split(ansi.Wrap(l, width, ""), "\n")...)
	}
	if len(out) > 4 {
		out = append(out[:3], ansi.Truncate(strings.Join(out[3:], " "), width, "…"))
	}
	return out
}

// DrawDiffPane draws the pane.
func DrawDiffPane(d DiffPane) DiffDrawn {
	width, height := max(1, d.Width), max(1, d.Height)
	keys := d.Keys
	if keys == "" {
		keys = "D: next view   Shift+Up/Down or wheel: scroll"
	}
	head := []string{HeadingStyle.Render(ansi.Truncate(OneLine(d.Title), width, "…"))}
	if height > 2 {
		against := strings.Split(ansi.Wrap(OneLine(d.Against), width, ""), "\n")
		if len(against) > 3 {
			against = append(against[:2], ansi.Truncate(strings.Join(against[2:], " "), width, "…"))
		}
		if d.Turn != "" {
			for _, strip := range wrapStrip(OneLine(d.Turn), width) {
				if d.Dim {
					strip = DimStyle.Render(strip)
				}
				head = append(head, strip)
			}
		}
		if d.Dim {
			for i := range against {
				against[i] = DimStyle.Render(against[i])
			}
		}
		head = append(head, against...)
		head = append(head, DimStyle.Render(ansi.Truncate(OneLine(keys), width, "…")))
	}
	var body []string
	add := func(style func(...string) string, text string) {
		for _, l := range strings.Split(ansi.Wrap(ExpandTabs(text), width, ""), "\n") {
			if style != nil {
				l = style(l)
			}
			body = append(body, l)
		}
	}
	firstRow := map[int]int{} // the body row each line of Text starts at
	cursorRows := [2]int{-1, -1}
	if d.Note != "" {
		add(DimStyle.Render, d.Note)
	} else {
		if len(d.Files) == 0 {
			add(DimStyle.Render, "No changes against this point.")
		} else {
			add(HeadingStyle.Render, fmt.Sprintf("%d changed file(s)", len(d.Files)))
			for _, f := range d.Files {
				counts := fmt.Sprintf("+%d -%d", f.Added, f.Deleted)
				if f.Binary {
					counts = "binary"
				}
				add(nil, "  "+OneLine(f.Path)+"  "+counts)
			}
			if d.FilesCut {
				add(DimStyle.Render, "  (more files changed than are listed)")
			}
		}
		for _, l := range d.After {
			add(DimStyle.Render, l)
		}
		body = append(body, "")
		lines := strings.Split(strings.TrimRight(d.Text, "\n"), "\n")
		gutter := d.Gutter != nil && len(d.Gutter) == len(lines)
		numW := 0
		if gutter {
			for _, g := range d.Gutter {
				numW = max(numW, ansi.StringWidth(g.Num))
			}
		}
		gw := 0
		if gutter {
			gw = 3 // the cursor's column, the mark's, a space
			if numW > 0 {
				gw += numW + 1
			}
		}
		for i, line := range lines {
			// A tab is drawn as the spaces it stands for: the width is
			// counted on what the terminal shows, so a row never runs past
			// the pane (and leaves old rows on screen).
			line = ExpandTabs(line)
			var style func(...string) string
			switch {
			case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"), strings.HasPrefix(line, "diff --git"):
				style = HeadingStyle.Render
			case strings.HasPrefix(line, "@@"):
				style = foldStyle.Render
			case strings.HasPrefix(line, "+"):
				style = doneStyle.Render
			case strings.HasPrefix(line, "-"):
				style = killedStyle.Render
			}
			firstRow[i] = len(body)
			if !gutter {
				add(style, line)
				continue
			}
			picked := i == d.Cursor || (d.SelFrom >= 0 && i >= min(d.SelFrom, d.SelTo) && i <= max(d.SelFrom, d.SelTo))
			if picked {
				style = diffCursorStyle.Render
			}
			lead := " "
			switch {
			case i == d.Cursor:
				lead = "▸"
			case picked:
				lead = "┃"
			}
			g := d.Gutter[i]
			mark := " "
			if g.Mark != "" {
				mark = g.Mark
			}
			num := ""
			if numW > 0 {
				num = strings.Repeat(" ", numW-ansi.StringWidth(g.Num)) + g.Num + " "
			}
			pre := lead + mark + " " + num
			blank := strings.Repeat(" ", gw)
			rows := strings.Split(ansi.Wrap(line, max(1, width-gw), ""), "\n")
			for j, r := range rows {
				p := blank
				if j == 0 {
					p = pre
				}
				if style != nil {
					r = style(r)
				}
				body = append(body, foldStyle.Render(p)+r)
			}
			if i == d.Cursor {
				cursorRows = [2]int{firstRow[i], len(body) - 1}
			}
		}
		if d.Cut {
			body = append(body, "")
			add(DimStyle.Render, DiffCapNote)
		}
	}
	var foot []string
	for _, b := range d.Box {
		foot = append(foot, ansi.Truncate(b, width, ""))
	}
	if d.Footer != "" {
		foot = append(foot, DimStyle.Render(ansi.Truncate(OneLine(d.Footer), width, "…")))
	}
	room := max(1, height-len(head)-len(foot))
	scroll := d.Scroll
	if d.Follow && cursorRows[0] >= 0 {
		if cursorRows[0] < scroll {
			scroll = cursorRows[0]
		}
		if cursorRows[1] >= scroll+room {
			scroll = cursorRows[1] - room + 1
		}
	}
	scroll = min(max(scroll, 0), max(0, len(body)-room))
	end := min(len(body), scroll+room)
	first, firstAt := -1, -1
	for i, at := range firstRow {
		if at >= scroll && at < end && (firstAt < 0 || at < firstAt) {
			first, firstAt = i, at
		}
	}
	shown := append(head, body[scroll:end]...)
	if len(foot) > 0 {
		for len(shown) < height-len(foot) {
			shown = append(shown, "")
		}
		shown = append(shown, foot...)
	}
	return DiffDrawn{Text: strings.Join(shown, "\n"), Scroll: scroll, FirstLine: first}
}

// diffTabWidth is how many columns a tab in a diff stands for (the same four
// spaces a message to an agent gets for one).
const diffTabWidth = 4

// ExpandTabs turns each tab in each line of s into spaces up to the next
// tab stop, counting the columns the text before it takes.
func ExpandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	col := 0
	for _, r := range s {
		switch r {
		case '\t':
			n := diffTabWidth - col%diffTabWidth
			b.WriteString(strings.Repeat(" ", n))
			col += n
		case '\n':
			b.WriteRune(r)
			col = 0
		default:
			b.WriteRune(r)
			col += ansi.StringWidth(string(r))
		}
	}
	return b.String()
}
