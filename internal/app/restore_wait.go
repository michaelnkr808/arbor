package app

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
)

// This file is the shell's part of an R that waits for Arbor to read which
// agents a restart stopped (agentops restore.go): the question comes up by
// itself once Arbor knows, but only where the owner pressed R. Esc drops the
// wait; an owner who moved to another view, panel or project is told to press
// R again instead.

// beginRestore is R: the Tree's R, noting where the owner is when it waits.
func (m *Model) beginRestore() tea.Cmd {
	cmd := m.tv.BeginRestoreAll()
	if m.tv.RestoreWaiting() {
		m.restoreFrom = m.restoreSpot()
	}
	return cmd
}

// restoreSpot names where the owner is: the view, the open panel, the inbox
// (Tab) and the open project.
func (m *Model) restoreSpot() string {
	return fmt.Sprintf("%v|%v|%v|%s", m.view, m.one.overlay, m.inboxShowing(), m.project.ID)
}

// restoreAfterLoad runs after a poll and at the wait's deadline: an R that
// waited asks now, unless something has the keyboard or the owner moved on.
func (m *Model) restoreAfterLoad() tea.Cmd {
	if !m.tv.RestoreWaiting() {
		return nil
	}
	return m.tv.RestoreAfterLoad(m.waitBusy() || m.restoreSpot() != m.restoreFrom)
}

// restoreEsc drops a waiting R on Esc, before Esc does what it does anyway.
// It reports whether one was waiting.
func (m *Model) restoreEsc(k tea.KeyMsg) bool {
	return k.String() == "esc" && m.tv.CancelRestoreWait()
}
