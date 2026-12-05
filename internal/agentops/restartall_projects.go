package agentops

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

// This file makes :restart cover every project in one go, without opening
// any of them.
//
// The idea in plain words: a restart needs the agent's node, and the node is
// in its own project's tree. So each project's agents are planned in that
// project (under its lock, Host.InProject), and each agent is restarted in its
// own project: when the next agent belongs to another project than the one the
// engine works on, the run goes on there through a message the shell hands to
// that project (restartNextMsg), as it hands every answer to the project it
// belongs to (MsgProject). The open project never changes.

// restartNextMsg moves a :restart run on to item Index, in the project of
// that item.
type restartNextMsg struct {
	Index   int
	Project string
}

// planRestartAll plans :restart over every project: the rows of the project
// the engine works on (and of Other, which belongs to no project) first, then
// each other project's, each planned in its own project.
func (m *State) planRestartAll(rows []RestartRow) *restartRun {
	here := m.host.Project().ID
	order := []string{here}
	by := map[string][]RestartRow{}
	for _, r := range rows {
		id := r.ProjectID
		if id == "" {
			id = here
		}
		if _, seen := by[id]; !seen && id != here {
			order = append(order, id)
		}
		by[id] = append(by[id], r)
	}
	run := &restartRun{}
	for _, id := range order {
		var part *restartRun
		if why := m.host.InProject(id, func() { part = m.planRestart(by[id]) }); why != "" {
			for _, r := range by[id] {
				if r.Worker {
					run.Workers++
					continue
				}
				run.Skipped = append(run.Skipped, restartSkip{Name: r.Name, Project: r.Project, Why: common.CleanLine(why, 80)})
			}
			continue
		}
		for i := range part.Items {
			part.Items[i].ProjectID = id
		}
		run.Items = append(run.Items, part.Items...)
		run.Skipped = append(run.Skipped, part.Skipped...)
		run.LeftRunning = append(run.LeftRunning, part.LeftRunning...)
		run.Refused = append(run.Refused, part.Refused...)
		run.Workers += part.Workers
	}
	return run
}

// restartFrom restarts item i in its own project. When the engine works on
// another project now, the run goes on in the item's project (restartNextMsg).
// After the last item the pane closes with how it went.
func (m *State) restartFrom(i int) tea.Cmd {
	run := m.fold.Restart
	for ; i < len(run.Items); i++ {
		it := run.Items[i]
		run.Next = i
		if p := it.ProjectID; p != m.host.Project().ID {
			return func() tea.Msg { return restartNextMsg{Index: i, Project: p} }
		}
		// The plan was made a while ago: a lead that got workers since is left alone.
		why := ""
		for _, cur := range m.host.RestartRows() {
			if cur.Key == it.Row.Key {
				if why = restartCrewWhy(cur); why == "" {
					why = m.restartBackgroundWhy(cur)
				}
				break
			}
		}
		if why != "" {
			run.Failed = append(run.Failed, restartFail{it.Row.Name, why})
			continue
		}
		return m.restartStep(i)
	}
	run.Next = len(run.Items)
	m.closeFold()
	m.host.SetNotice(run.finalNotice())
	return nil
}

// RefuseStep takes a message that would only start a step in a project that
// can't be worked on now (another window holds it, or Arbor no longer lists
// it): a step that has done nothing yet, so it is not kept waiting for the
// lock. :restart's next agent is skipped with why, and the run goes on with
// the one after it; a look at merges is dropped (the next poll looks again). The bool is false for any other message (a result of
// something already done waits for the lock instead).
func (m *State) RefuseStep(msg tea.Msg, why string) (tea.Cmd, bool) {
	if _, look := msg.(foldWatchMsg); look {
		return nil, true // only a look at merges: the next poll looks again
	}
	next, ok := msg.(restartNextMsg)
	if !ok {
		return nil, false
	}
	f := m.fold
	if f == nil || f.Restart == nil || next.Index != f.Restart.Next || next.Index >= len(f.Restart.Items) {
		return nil, true
	}
	run := f.Restart
	run.Failed = append(run.Failed, restartFail{run.Items[next.Index].Row.Name, common.CleanLine(why, 100)})
	return m.restartFrom(next.Index + 1), true
}

// handleRestartNext goes on with the run in the item's project, which the
// engine works on now.
func (m *State) handleRestartNext(msg restartNextMsg) tea.Cmd {
	f := m.fold
	if f == nil || f.Restart == nil || msg.Index != f.Restart.Next || f.Restart.Items[msg.Index].ProjectID != m.host.Project().ID {
		return nil
	}
	return m.restartFrom(msg.Index)
}
