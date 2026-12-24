package app

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// This file is the shell's part of an R that waits for Arbor to read which
// agents a restart stopped, or for a start to end (agentops restore.go): the
// question comes up by itself then, but only where the owner pressed R. Esc
// drops the wait; an owner who moved to another view, panel or project is told
// to press R again instead.

// beginRestore is R: the Tree's R, noting where the owner is when it waits.
func (m *Model) beginRestore() tea.Cmd {
	cmd := m.tv.BeginRestoreAll()
	if m.tv.RestoreWaiting() {
		m.restoreFrom, m.restoreKeySeq = m.restoreSpot(), m.one.keySeq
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
	if !m.tv.RestoreWaiting() || m.tv.RestoreWaitsForStart() {
		return nil
	}
	return m.restoreAsks()
}

func (m *Model) restoreAsks() tea.Cmd {
	cmd := m.tv.RestoreAfterLoad(m.restoreBusy())
	if m.tv.RestorePending() && m.one.overlay == ovPipeline {
		m.pipe.over = true
	}
	return cmd
}

func (m *Model) restoreBusy() bool {
	if m.restoreSpot() != m.restoreFrom {
		return true
	}
	if m.pipelineTakesR() {
		m.one.overlay = ovNone
		defer func() { m.one.overlay = ovPipeline }()
	}
	return m.waitBusy()
}

func (m *Model) restoreAfterStart() tea.Cmd {
	if !m.tv.RestoreWaitsForStart() || m.agents.StartBusy() {
		return nil
	}
	said := m.notice
	if m.agents.StartFailed() {
		m.tv.CancelRestoreWait()
		m.notice = "R did nothing: press it again to restore the stopped agents"
	} else {
		cmd := m.restoreAsks()
		if m.tv.RestorePending() {
			alone := m.one.keySeq == m.restoreKeySeq
			m.gateTrack(alone)
			if alone {
				m.one.openedID, m.one.openedRead = m.onePanelID(), false
			}
			return cmd
		}
	}
	if said != "" && said != m.notice {
		m.notice = strings.TrimRight(said, ". ") + ". " + m.notice
	}
	return nil
}

// restoreEsc drops a waiting R on Esc, before Esc does what it does anyway.
// It reports whether one was waiting.
func (m *Model) restoreEsc(k tea.KeyMsg) bool {
	return k.String() == "esc" && m.tv.CancelRestoreWait()
}
