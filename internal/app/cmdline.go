package app

import (
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the one-line editor that vim mode shows at the bottom of the
// screen: "/" for a search and ":" for a command. It is a tiny text box of
// our own (a string and a few keys) because the line only ever holds a few
// words, and it must never touch another text box.

// maxLineRunes keeps a pasted wall of text from filling the line.
const maxLineRunes = 200

// lineEdit is the line being typed, if any.
type lineEdit struct {
	kind common.LineKind
	text string
	// tab is the folder completion: its Matches are listed above the line
	// after a second Tab.
	tab common.FolderTab
}

// open reports whether the line has the keyboard.
func (l lineEdit) open() bool { return l.kind != common.LineNone }

// view is the line as drawn in the status bar, with a block for the cursor.
func (l lineEdit) view() string {
	switch l.kind {
	case common.LineCommand:
		return ":" + l.text + "█"
	default:
		// a search line is drawn below
	}
	return "/" + l.text + "█"
}

// openLine starts a "/" or ":" line. Any half-typed motion is forgotten.
func (m *Model) openLine(kind common.LineKind) {
	m.motion.clear()
	m.line = lineEdit{kind: kind}
}

// handleLineKey handles a key while the line is open: Esc cancels, Enter runs
// it, Backspace deletes (and closes the line when it is already empty, like
// vim), and typed characters are added. It returns a command when running
// the line starts something.
func (m *Model) handleLineKey(msg tea.KeyMsg) tea.Cmd {
	l := &m.line
	if msg.Type == tea.KeyTab {
		l.completeFolder(m.userHome)
		return nil
	}
	l.tab.Clear() // any other key puts the match list away
	switch msg.Type {
	case tea.KeyEsc:
		*l = lineEdit{}
	case tea.KeyEnter:
		kind, text := l.kind, strings.TrimSpace(l.text)
		*l = lineEdit{}
		return m.runLine(kind, text)
	case tea.KeyBackspace, tea.KeyCtrlH: // many terminals send Backspace as Ctrl+H
		runes := []rune(l.text)
		if len(runes) == 0 {
			*l = lineEdit{}
			return nil
		}
		l.text = string(runes[:len(runes)-1])
	case tea.KeyCtrlU:
		l.text = ""
	case tea.KeySpace:
		l.addText(" ")
	case tea.KeyRunes:
		l.addText(string(msg.Runes))
	default:
		// other keys do nothing in the line
	}
	return nil
}

// addFolderWords is the start of a ":" command whose rest is a folder.
const addFolderWords = "project add "

// completeFolder is Tab on a line that holds a folder: the path
// of ":project add". Any other line ignores Tab.
func (l *lineEdit) completeFolder(userHome string) {
	if l.kind == common.LineCommand && strings.HasPrefix(l.text, addFolderWords) {
		l.text = addFolderWords + l.tab.Press(strings.TrimPrefix(l.text, addFolderWords), userHome)
	}
}

// addText appends typed or pasted text, keeping only printable characters.
func (l *lineEdit) addText(text string) {
	for _, r := range text {
		if unicode.IsPrint(r) && len([]rune(l.text)) < maxLineRunes {
			l.text += string(r)
		}
	}
}

// runLine carries out an accepted line.
func (m *Model) runLine(kind common.LineKind, text string) tea.Cmd {
	switch kind {
	case common.LineSearch:
		m.searchFrom(text)
		return nil
	default:
		// a command line is run below
	}
	return m.runCommand(text)
}

// runCommand runs one ":" command, for example "close" or "project Notes".
// The first word is the command and the rest, trimmed, is its argument.
func (m *Model) runCommand(text string) tea.Cmd {
	word, arg, _ := strings.Cut(text, " ")
	arg = strings.TrimSpace(arg)
	if word == "" {
		return nil
	}
	// The palette (palette.go): the word may be a few letters of a command.
	if cmd, ok := m.runPalette(word, arg); ok {
		return cmd
	}
	m.notice = "Unknown command: " + common.Shorten(text, 40)
	return nil
}

// commandProject is ":project <name>": the list's cursor goes to that
// project's heading, as Enter on the Projects page does. ":project add
// <path>" adds a folder as a project (addProjectNotice) and goes to it.
func (m *Model) commandProject(name string) {
	if word, path, _ := strings.Cut(name, " "); word == "add" {
		if strings.TrimSpace(path) == "" {
			m.notice = "Usage: :project add <path>"
			return
		}
		if r := m.addProjectNotice(strings.TrimSpace(path)); r.ok {
			m.agents.GoToProject(r.project.ID) // listed at once (addProjectFolder), not only after the next poll
		}
		return
	}
	if name == "" {
		m.notice = "Usage: :project <name>, or :project add <path>"
		return
	}
	all, err := m.ws.ListProjects()
	if err != nil {
		m.notice = "Could not read the project list: " + err.Error()
		return
	}
	p, problem := findProject(all, name)
	if problem != "" {
		m.notice = problem
		return
	}
	m.goToProject(p)
}

// findProject picks the project a typed name means: an exact name (ignoring
// case), else the only name that starts with it, else the only one that
// contains it. problem says why none was picked.
func findProject(all []workspace.Project, name string) (p workspace.Project, problem string) {
	name = strings.ToLower(name)
	tests := []func(string) bool{
		func(s string) bool { return s == name },
		func(s string) bool { return strings.HasPrefix(s, name) },
		func(s string) bool { return strings.Contains(s, name) },
	}
	for _, match := range tests {
		var found []workspace.Project
		for _, c := range all {
			if match(strings.ToLower(c.Name)) {
				found = append(found, c)
			}
		}
		switch len(found) {
		case 0:
			continue
		case 1:
			return found[0], ""
		}
		return p, "More than one project matches " + common.Shorten(name, 30)
	}
	return p, "No project named " + common.Shorten(name, 30)
}
