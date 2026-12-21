package app

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

func (m *Model) replyProjectCommand(head agentsview.Row) tea.Cmd {
	if why := m.agents.CursorJumped("r"); why != "" {
		m.notice = why
		return nil
	}
	if why := m.keysIn(head.ProjectID, func() {}); why != "" {
		m.notice = why + ", so r did nothing"
		return nil
	}
	m.agents.BeginProjectReply(head.ProjectID, common.CleanLine(head.Name, 30), func(r agentsview.Row) string { return m.closeBusyOn(r.Key) })
	return nil
}

func (m *Model) projectAskKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if !m.agents.ProjectAskOn() {
		return nil, false
	}
	if msg.String() == "y" && !msg.Paste {
		if why := m.keysIn(m.agents.ProjectAskProject(), func() {}); why != "" {
			m.notice = why + ", so y did nothing (Esc closes the question)"
			return nil, true
		}
	}
	return m.agents.ProjectAskKey(msg)
}

type projectAsker struct{ a *agentsview.State }

func (p projectAsker) QuestionOpen() bool { return p.a.ProjectAskOn() }
