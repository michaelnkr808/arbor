package agentops

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

// BeginRestartOne is ":restart NAME": :restart for the one listed agent with
// this row key (the caller picks it by name), in whichever project it is. It
// asks the same question and runs the same steps as :restart; an agent the
// plan leaves alone is refused with the plan's reason, and nothing else is
// touched.
func (m *State) BeginRestartOne(key string) tea.Cmd {
	if m.fold != nil {
		m.host.SetNotice(m.paneRefusal())
		return nil
	}
	if m.newStartUnderWay() {
		m.host.SetNotice("Nothing was restarted: " + startUnderWay)
		return nil
	}
	var rows []RestartRow
	for _, r := range m.host.RestartRows() {
		if r.Key == key {
			rows = append(rows, r)
		}
	}
	if m.listNotReadFor(rows) {
		m.host.SetNotice(agentListNotRead)
		return nil
	}
	if len(rows) == 0 {
		m.host.SetNotice("That agent is not on the list any more")
		return nil
	}
	name := common.CleanLine(rows[0].Name, common.MaxTitleRunes)
	run := m.planRestartAll(rows)
	if len(run.Items) == 0 {
		why := "Arbor can't restart it right now"
		switch {
		case run.Workers > 0:
			why = "it is a crew worker, which belongs to its lead"
		case len(run.Skipped) > 0:
			why = run.Skipped[0].Why
		case len(run.LeftRunning) > 0:
			why = "another copy of its conversation is open"
		case len(run.Refused) > 0:
			why = run.Refused[0].Why
		}
		m.host.SetNotice("Not restarted: " + name + ": " + common.CleanLine(why, 400))
		return nil
	}
	m.fold = &agentFold{Phase: foldReady, Mode: modeRestartAll, Restart: run}
	m.host.SetNotice(m.restartHint())
	return nil
}
