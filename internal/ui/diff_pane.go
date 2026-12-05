package ui

import (
	"fmt"
	"strings"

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
	Files    []DiffFile // changed files
	FilesCut bool       // more files changed than are listed
	Text     string     // the diff (already free of control characters)
	Cut      bool       // the diff was cut at the size cap
	Note     string     // "Reading the diff..." or the reason it failed; replaces the body
	Scroll   int        // first body line shown
	Width    int
	Height   int
}

// DiffCapNote is the line shown when a diff was cut at the size cap.
const DiffCapNote = "The diff is longer than Arbor shows, so it stops here. Run git diff in the worktree for the rest."

// RenderDiffPane draws the pane and returns the scroll it actually used (the
// caller's scroll, kept inside the body).
func RenderDiffPane(d DiffPane) (string, int) {
	width, height := max(1, d.Width), max(1, d.Height)
	head := []string{HeadingStyle.Render(ansi.Truncate(OneLine(d.Title), width, "…"))}
	if height > 2 {
		head = append(head, ansi.Truncate(OneLine(d.Against), width, "…"),
			DimStyle.Render(ansi.Truncate("D: next view   Shift+Up/Down or wheel: scroll", width, "…")))
	}
	var body []string
	add := func(style func(...string) string, text string) {
		for _, l := range strings.Split(ansi.Wrap(text, width, ""), "\n") {
			if style != nil {
				l = style(l)
			}
			body = append(body, l)
		}
	}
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
		body = append(body, "")
		for _, line := range strings.Split(strings.TrimRight(d.Text, "\n"), "\n") {
			switch {
			case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"), strings.HasPrefix(line, "diff --git"):
				add(HeadingStyle.Render, line)
			case strings.HasPrefix(line, "@@"):
				add(foldStyle.Render, line)
			case strings.HasPrefix(line, "+"):
				add(doneStyle.Render, line)
			case strings.HasPrefix(line, "-"):
				add(killedStyle.Render, line)
			default:
				add(nil, line)
			}
		}
		if d.Cut {
			body = append(body, "")
			add(DimStyle.Render, DiffCapNote)
		}
	}
	room := max(1, height-len(head))
	scroll := min(max(d.Scroll, 0), max(0, len(body)-room))
	end := min(len(body), scroll+room)
	return strings.Join(append(head, body[scroll:end]...), "\n"), scroll
}
