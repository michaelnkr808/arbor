package app

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func (h treeHost) StopEndedAgentPane(ctx context.Context, session, pane string, pid int) (string, error) {
	out, err := h.m.agents.StopEndedPane(ctx, session, pane, pid)
	if err != nil {
		return "", err
	}
	switch out {
	case tmuxdesk.Stopped:
		return agentops.WasClosed, nil
	case tmuxdesk.NameTaken:
		return "had already closed (another agent now has its tmux name and was left alone)", nil
	case tmuxdesk.AlreadyGone:
	}
	return "had already closed", nil
}

func (h treeHost) EndedRowForgotten(session string) {
	h.m.agents.ForgetEndedStart(session)
}

func (m *Model) endedNodeFor(row agentsview.Row) string {
	if !agentsview.IsEndedRow(row) {
		return ""
	}
	if n := agentops.EndedRecord(m.keyStore().tree.State().Nodes, row.TmuxName); n != nil {
		return n.ID
	}
	return ""
}

func (m *Model) oneEndedAgain(row agentsview.Row, key string) tea.Cmd {
	name := agentRowName(row)
	if why := m.agents.CursorJumped(key); why != "" {
		m.notice = why
		return nil
	}
	if why := m.closeBusyOn(row.Key); why != "" {
		m.notice = why + ", so " + key + " did nothing"
		return nil
	}
	gone := m.agents.EndedPaneGone(row)
	var cmd tea.Cmd
	why := m.keysIn(m.rowProject(row), func() {
		id := m.endedNodeFor(row)
		if id == "" {
			m.notice = name + " has ended, and Arbor can't tell which of its records started it in " + m.keyStore().proj.Name + ", so " + key + " did nothing; its pane is left as it is"
			return
		}
		if gone {
			if cmd = m.tv.StartEndedGone(id); cmd != nil {
				m.agents.ForgetGoneStart(row)
			}
			return
		}
		cmd = m.tv.StartEndedAgain(id)
	})
	if why != "" {
		m.notice = why + ", so " + key + " did nothing"
	}
	return cmd
}

func (m *Model) oneEndedDelete(row agentsview.Row) tea.Cmd {
	name := agentRowName(row)
	if why := m.agents.CursorJumped("d"); why != "" {
		m.notice = why
		return nil
	}
	if why := m.closeBusyOn(row.Key); why != "" {
		m.notice = why + ", so d did nothing"
		return nil
	}
	gone := m.agents.EndedPaneGone(row)
	var cmd tea.Cmd
	why := m.keysIn(m.rowProject(row), func() {
		id := m.endedNodeFor(row)
		if id == "" {
			m.notice = name + " has ended, and Arbor can't tell which of its records started it in " + m.keyStore().proj.Name + ", so d did nothing; its pane is left as it is"
			return
		}
		cmd = m.tv.BeginDeleteEnded(id, gone)
	})
	if why != "" {
		m.notice = why + ", so d did nothing"
	}
	return cmd
}
