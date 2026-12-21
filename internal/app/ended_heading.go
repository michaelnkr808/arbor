package app

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

func endedHeading(row agentsview.Row) bool {
	return row.Head && row.Remote == nil && row.ProjectID != "" && row.ProjectID != agentsview.RecentKey
}

func (m *Model) endedRowsUnder(project string) []agentsview.Row {
	var out []agentsview.Row
	for _, r := range m.agents.InboxRows() {
		if r.ProjectID == project && agentsview.IsEndedRow(r) {
			out = append(out, r)
		}
	}
	return out
}

func (m *Model) endedHeadingDelete(head agentsview.Row) tea.Cmd {
	if why := m.agents.CursorJumped("d"); why != "" {
		m.notice = why
		return nil
	}
	name := common.CleanLine(head.Name, 30)
	rows := m.endedRowsUnder(head.ProjectID)
	if len(rows) == 0 {
		m.notice = "Move onto an agent first; no agent under " + name + " has ended, so d has nothing to remove"
		return nil
	}
	project := head.ProjectID
	var cmd tea.Cmd
	why := m.keysIn(project, func() {
		picks := make([]agentops.EndedPick, 0, len(rows))
		for _, r := range rows {
			id, gone := m.endedNodeFor(r), m.agents.EndedPaneGone(r)
			pick := agentops.EndedPick{NodeID: id, Name: agentRowName(r), Gone: gone}
			key := r.Key
			pick.Check = func() string { return m.endedRowStill(key, id, gone, project) }
			picks = append(picks, pick)
		}
		cmd = m.tv.BeginDeleteEndedAll(name, picks)
	})
	if why != "" {
		m.notice = why + ", so d did nothing"
	}
	return cmd
}

func (m *Model) endedRowStill(key, id string, gone bool, project string) string {
	if why := m.closeBusyOn(key); why != "" {
		return why
	}
	var row agentsview.Row
	found := false
	for _, r := range m.endedRowsUnder(project) {
		if r.Key == key {
			row, found = r, true
		}
	}
	switch {
	case !found:
		return "it is no longer an ended agent under this heading"
	case m.rowProject(row) != project:
		return "its record is in another project; d on its row removes it"
	case id == "":
		return "Arbor can't tell which of its records started it"
	case m.endedNodeFor(row) != id || m.agents.EndedPaneGone(row) != gone:
		return "it changed while Arbor asked"
	}
	return ""
}
