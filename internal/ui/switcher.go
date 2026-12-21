package ui

import (
	"fmt"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// SwitcherMode is which step of the project switcher is showing.
type SwitcherMode int

// The steps of the switcher.
const (
	SwitchList    SwitcherMode = iota // the list of projects
	SwitchAdd                         // typing a folder to add
	SwitchRename                      // typing a new name
	SwitchConfirm                     // "remove this project? y/n"
)

// SwitcherRow is one project in the list. No project is marked "open": every
// project behaves the same.
type SwitcherRow struct {
	Name   string
	Folder string // already shortened for display; empty for Personal
}

// SwitcherView is everything the Projects page needs to draw itself. The
// app owns the state; this package only turns it into text.
type SwitcherView struct {
	Rows   []SwitcherRow
	Cursor int
	Mode   SwitcherMode
	Input  string // the text input's own view, used in Add and Rename
	// Matches are the folders a second Tab found, drawn under the input.
	Matches []string
	Message string // a plain one-line error or hint, may be empty
	// EscBack is true when Esc goes back to Home (the list was opened from
	// there): the list's hint says "Esc back" instead of "Esc close".
	EscBack bool
}

// maxSwitcherWidth keeps the box readable on wide terminals.
const maxSwitcherWidth = 72

// RenderSwitcher draws the Projects page's list centered in a width x height
// window, the same way the other pop-up panels are drawn.
func RenderSwitcher(v SwitcherView, width, height int) string {
	contentW := max(1, min(maxSwitcherWidth, width-6))
	innerW := popupInner(contentW)
	// Leave room for the box, the hint and the message.
	room := max(1, height-8)

	lines := switcherRows(v, innerW, room)
	lines = append(lines, popLine("", innerW))
	switch v.Mode {
	case SwitchAdd, SwitchRename:
		lines = append(lines, popLine(v.Input, innerW))
		for _, match := range v.Matches {
			lines = append(lines, popLine(ThemeOn(ThemeDim).Render("  "+match), innerW))
		}
	case SwitchConfirm:
		lines = append(lines, popupWrap(RemoveQuestion(v.Rows[v.Cursor].Name), contentW, innerW, ThemeKilled)...)
	default:
		// the list mode has no extra line
	}
	lines = append(lines, ThemeHint(innerW, switcherFooter(v.Mode, v.EscBack)))
	// The message is wrapped, not cut; a long folder path in it is written short.
	if v.Message != "" {
		lines = append(lines, popLine("", innerW))
		lines = append(lines, popupWrap(ShortPaths(v.Message), contentW, innerW, ThemeKilled)...)
	}
	return popupPlaceAt(lipgloss.Top, "Projects", lines, innerW, width, height) // a page: at the top, under its title
}

// switcherRows draws at most room rows, scrolled so the cursor row shows.
func switcherRows(v SwitcherView, innerW, room int) []string {
	start := 0
	if v.Cursor >= room {
		start = v.Cursor - room + 1
	}
	var out []string
	for i := start; i < len(v.Rows) && len(out) < room; i++ {
		out = append(out, switcherRow(v.Rows[i], i == v.Cursor, innerW))
	}
	return out
}

// switcherRow is "name  folder"; the cursor row has the selected background
// and the amber bar.
func switcherRow(r SwitcherRow, selected bool, innerW int) string {
	name := ansi.Truncate(r.Name, 16, "…")
	folder := r.Folder
	if folder == "" {
		folder = "no folder: for agents outside any project"
	}
	return ThemeRow(fmt.Sprintf("%-18s %s", name, PathCut(folder, max(1, innerW-20))), innerW, selected)
}

// switcherFooter is the hints for a mode.
func switcherFooter(mode SwitcherMode, escBack bool) []Hint {
	switch mode {
	case SwitchAdd:
		return Hints("↵ add this folder", "Tab complete", "Esc back")
	case SwitchRename:
		return Hints("↵ rename", "Esc back")
	case SwitchConfirm:
		return Hints("y remove", "n cancel")
	default:
		// the list mode uses the footer below
	}
	return Hints("↵ go to", "c start agent", "a add folder", "r rename", "d remove", escCloseOrBack(escBack))
}

// RemoveQuestion is the one y/n question for taking a project off the list:
// what happens to its agents, said before the y.
func RemoveQuestion(name string) string {
	return "Remove " + name + " from the list? y/n. Its running agents move to Other; its paused and stopped agents leave the list (R can't restore them) until the folder is added again. Nothing is deleted."
}
