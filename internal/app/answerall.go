package app

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

// This file is the shell's side of "answer them all" (agentsview/answer_all.go):
// after a numbered answer, Arbor may offer to answer the other agents that
// show the very same question.
//
// The idea in plain words: the offer is a y/n question like any other, so it
// gets the keys first while it waits (only y answers; any other key drops
// it), it is drawn in the panel before y can be taken (oneHold), and it never
// stays up under something else: when another panel, list or question opens,
// the offer is dropped, so a y meant for that one can never answer the agents.

// answerAllKey gives the key to the offer while it waits. The bool is true
// when the offer took it.
func (m *Model) answerAllKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if !m.agents.AnswerAllOn() {
		return nil, false
	}
	return m.agents.AnswerAllKey(msg)
}

// answerAllGuard runs after every update: an offer that waits while
// something else has come up (another view, a panel, a list, a question, the
// palette) is dropped, and the bottom line says so after what it says now.
func (m *Model) answerAllGuard() tea.Cmd {
	if !m.agents.AnswerAllOn() || m.answerAllFree() {
		return nil
	}
	said := m.notice
	cmd := m.agents.DropAnswerAll("")
	const note = "The offer to answer the other agents was dropped: something else opened (they still wait)"
	if said != "" {
		m.notice = said + " · " + note
	} else {
		m.notice = note
	}
	return cmd
}

// answerAllFree reports whether nothing but the offer has the keys: the list
// shows, with no panel, list, question or line of its own open.
func (m *Model) answerAllFree() bool {
	return m.view == common.ViewAgents && !m.oneOverlayOpen() && !m.reviewPaneShowing() && !m.reviewHasKeys() &&
		!m.tv.AgentFoldOpen() && !m.tv.ConfirmOpen() && !m.tv.StopPending() && !m.tv.RestorePending() &&
		!m.agents.PromptOpen() && !m.agents.ReplyOpen() && !m.agents.AnswerModeOn() && !m.agents.DiffShown() &&
		!m.agents.NotesTakeKeys() && // a diff that has the keys, or keys held after it went (agentsview/diff_notes.go)
		!m.oneRecordOpen() && !m.switcherOpen() && !m.helpOpen &&
		!m.agentPickerOpen() && !m.reviewPickerOpen() && m.closing.phase != closeConfirm
}
