package app

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

// This file is the second switching helper: after an answer, go to the next
// agent that needs you (a Settings row, off by default). The first, the flip
// key, is in update_nav.go and agentsview/agents_flip.go.
//
// The idea in plain words: when several agents wait for you, answering one
// and then pressing W for the next is two steps every time. With the setting
// on, a reply or a numbered answer that went through is followed by what W
// does, so the next one is under the cursor at once. A failed send never moves
// the cursor (you may want to try again), and nothing moves while you are in
// the middle of something else.

// afterAnswer runs after every update: when msg is the good end of an answer
// the owner gave by hand and the setting is on, it does what W does.
func (m *Model) afterAnswer(msg tea.Msg) {
	name, ok := agentsview.AnswerSent(msg)
	if !ok || !m.keys.Settings.NextAfterAnswer || m.ownerBusy() || m.agents.AnswerAllPending() {
		return // with an offer to answer the others coming, the cursor moves once it is settled (agentsview AnswerAllSettledMsg)
	}
	said := m.notice                                                  // "Replied to X": kept in front of where the cursor went
	m.agents.NextUpAfterAnswer(name, agentsview.AlsoAnswered(msg)...) // and never on an agent answering them all just answered
	if ran, ok := msg.(agentsview.AnswerAllSettledMsg); ok && ran.Ran {
		m.notice = said // "Answered 2 of 3; skipped: ...", and nothing else
		return
	}
	if said != "" && m.notice != said {
		m.notice = said + " · " + m.notice
	}
}

// ownerBusy reports whether the owner is in the middle of something the
// cursor must not jump away from: typing (a reply box, the palette, a search,
// a question, a picker), or any panel, list or other view that is open.
func (m *Model) ownerBusy() bool {
	return m.view != common.ViewAgents || m.onePanelKind() != panelNone ||
		m.line.open() || m.switcherOpen() || m.helpOpen ||
		m.agents.ReplyOpen() || m.agents.PromptOpen() || m.agents.AnswerModeOn() ||
		m.agentPickerOpen() || m.reviewPickerOpen()
}
