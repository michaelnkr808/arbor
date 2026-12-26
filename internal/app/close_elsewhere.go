package app

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

type closeLookedMsg struct {
	arg, at string
	looked  agentsview.LookedElsewhere
	keySeq  int
}

func (m *Model) closeAfterLook(arg string) tea.Cmd {
	arg = strings.TrimSpace(arg)
	if strings.EqualFold(arg, "off") || m.closeAll != nil || m.closing.phase != closeNone {
		return m.closeCommand(arg)
	}
	row, _ := m.agents.CursorRow()
	key, project := row.Key, ""
	if arg != "" {
		key, _ = m.agentNamed(arg, "close")
	} else if head, ok := m.headingUnderCursor(); ok {
		project = head.ProjectID
	}
	look := m.agents.LookElsewhereAgain(func(rr agentsview.RestartRow) bool {
		return rr.Key == key || project != "" && rr.ProjectID == project
	})
	if look == nil {
		return m.closeCommand(arg)
	}
	at, seq := row.Key, m.one.keySeq
	return func() tea.Msg { return closeLookedMsg{arg, at, look(), seq} }
}

func (m *Model) closeLooked(msg closeLookedMsg) tea.Cmd {
	m.agents.SetElsewhere(msg.looked)
	if msg.keySeq != m.one.keySeq || !m.cursorOn(msg.at) || m.one.overlay != ovNone {
		m.notice = "Nothing was closed: you went on while Arbor looked at the agent's pane; :close again"
		return nil
	}
	cmd := m.closeCommand(msg.arg)
	m.gateTrack(true)
	return cmd
}
