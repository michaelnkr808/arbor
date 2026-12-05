package app

import (
	tea "github.com/charmbracelet/bubbletea"
)

// This file gives the full-screen lists (the project switcher and the
// agent pickers) the same vim motions as the left pane: counts, gg, G,
// Ctrl-d, Ctrl-u, and l for enter. They have no status bar, so searching and
// the command line are left out there; Esc still closes them.

// overlayMotion gives a key to the vim motions of a full-screen list while it
// shows its list. It reports whether the key was used.
func (m *Model) overlayMotion(msg tea.KeyMsg, l motionList) (tea.Cmd, bool) {
	if !m.Vim() {
		return nil, false
	}
	res := m.motion.feed(msg.String(), false)
	if !res.consumed {
		return nil, false
	}
	if res.mo.kind == motionRight {
		return l.enter(), true
	}
	m.applyListMotion(l, res.mo) // other kinds (h, folds, ...) do nothing here
	return nil, true
}

// enterPress is the Enter key press, for sending to a handler.
var enterPress = tea.KeyMsg{Type: tea.KeyEnter}

// switcherMotions is the project switcher's list.
func (m *Model) switcherMotions() motionList {
	s := m.switcher
	l := flatList(len(s.projects), &s.cursor, func(i int) string { return s.projects[i].Name }, m.overlayHalfPage())
	l.enter = func() tea.Cmd {
		_, cmd := m.handleSwitcherKey(enterPress)
		return cmd
	}
	return l
}
