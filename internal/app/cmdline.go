package app

import (
	"strconv"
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
	// ask is one of the person's own commands waiting for its y/n
	// (owncmds.go): the line shows the question, and y runs it.
	ask *ownAsk
	// refused says the last key's text was not put on the line, as it would
	// not fit (addText); the notice says so, and the palette rows stay away
	// for that one key so they do not cover it.
	refused bool
	// dropped says some text that arrived for the line was not put on it
	// (addText refused it). Editing never clears it, only Ctrl+U (the line
	// emptied) or the line closing: Enter on such a line runs nothing, so no
	// command and no search runs with a piece of what arrived missing,
	// whatever way the text came (typed, pasted whole, a burst of keys, a
	// paste read word by word).
	dropped bool
	pasted  bool
	under   *ownAsk
}

// open reports whether the line has the keyboard.
func (l lineEdit) open() bool { return l.kind != common.LineNone }

// view is the line as drawn in the status bar, with a block for the cursor.
func (l lineEdit) view() string {
	if l.ask != nil {
		return l.ask.question()
	}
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
	if kind == common.LineCommand {
		m.ownLoad() // the person's own commands, read again each time (owncmds.go)
	}
}

// handleLineKey handles a key while the line is open: Esc cancels, Enter runs
// it, Backspace deletes (and closes the line when it is already empty, like
// vim), and typed characters are added. It returns a command when running
// the line starts something.
func (m *Model) handleLineKey(msg tea.KeyMsg) tea.Cmd {
	l := &m.line
	if l.ask != nil { // y runs the person's command, any other key leaves it (owncmds.go)
		return m.ownAnswer(msg)
	}
	if msg.Type == tea.KeyTab {
		if say := l.completeFolder(m.userHome); say != "" {
			m.notice, l.refused = say, true
		}
		return nil
	}
	l.tab.Clear() // any other key puts the match list away
	l.refused = false
	switch msg.Type {
	case tea.KeyEsc:
		*l = lineEdit{}
	case tea.KeyEnter:
		kind, text, dropped := l.kind, strings.TrimSpace(l.text), l.dropped
		*l = lineEdit{}
		if dropped {
			m.notice = lineDroppedNotice
			return nil
		}
		return m.runLine(kind, text)
	case tea.KeyBackspace, tea.KeyCtrlH: // many terminals send Backspace as Ctrl+H
		runes := []rune(l.text)
		if len(runes) == 0 {
			*l = lineEdit{}
			return nil
		}
		l.text = string(runes[:len(runes)-1])
	case tea.KeyCtrlU:
		l.text, l.dropped = "", false
	case tea.KeySpace:
		m.lineAdd(" ")
	case tea.KeyRunes:
		m.lineAdd(string(msg.Runes))
	default:
		// other keys do nothing in the line
	}
	return nil
}

func (m *Model) lineKeyInText(k tea.KeyMsg) {
	if !m.line.open() && m.folderPromptOpen() {
		m.switcher.tab.Clear()
	} else {
		m.line.tab.Clear()
		m.line.pasted = true
	}
	if k.Type == tea.KeyEnter {
		m.lineHeld.said = m.lineHeld.seq
	}
}

const folderPasteBreakNotice = "A line break inside the pasted text was not taken as Enter: the folder was not added, and Enter adds what the prompt shows"

const linePasteBreakNotice = "A line break inside the pasted text was not taken as Enter: the rest is on the line, and Enter runs what the line shows"

// addFolderWords is the start of a ":" command whose rest is a folder.
const addFolderWords = "project add "

// completeFolder is Tab on a line that holds a folder: the path
// of ":project add". Any other line ignores Tab.
func (l *lineEdit) completeFolder(userHome string) string {
	if l.kind != common.LineCommand || !strings.HasPrefix(l.text, addFolderWords) {
		return ""
	}
	done := addFolderWords + l.tab.Press(strings.TrimPrefix(l.text, addFolderWords), userHome)
	if len([]rune(done)) > maxLineRunes {
		return "Not completed: the folder would make the line longer than " + strconv.Itoa(maxLineRunes) + " characters"
	}
	l.text = done
	return ""
}

// lineAdd is typed or pasted text for the line; text that does not fit is
// refused with a notice.
func (m *Model) lineAdd(text string) {
	if say := m.line.addText(text); say != "" {
		m.notice, m.line.refused, m.line.dropped = say, true, true
	}
}

// lineDroppedNotice is Enter on a line some text did not fit on (dropped).
var lineDroppedNotice = "Not run: more text arrived than the line holds (" + strconv.Itoa(maxLineRunes) + " characters)"

// addText appends typed or pasted text, keeping only printable characters.
// Text that does not fit is never put on the line, not even its start: the
// line stays as it was and the sentence returned says why ("" when it was
// added). So what the line holds is always all of what was typed, and Enter
// means what the person sees (a person's command never gets a shortened
// ARBOR_ARG, owncmds.go).
func (l *lineEdit) addText(text string) string {
	add := make([]rune, 0, len(text))
	for _, r := range text {
		if unicode.IsPrint(r) {
			add = append(add, r)
		}
	}
	switch {
	case len(add) == 0:
		return ""
	case len([]rune(l.text))+len(add) <= maxLineRunes:
		l.text += string(add)
		return ""
	case len(add) == 1:
		return "Not added: the line holds at most " + strconv.Itoa(maxLineRunes) + " characters"
	}
	return "Not pasted: the line holds at most " + strconv.Itoa(maxLineRunes) + " characters"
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
	if m.own.problem != "" { // it may be one of the person's commands that commands.json left out
		m.notice += " · " + m.own.problem
	}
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

func (l *lineEdit) QuestionOpen() bool { return l.ask != nil }
