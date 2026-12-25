package agentops

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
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

// withListedLeads leaves out the workers whose lead is not among the rows:
// the crew of a session :restart does not list (one in a terminal Arbor
// can't open, such as the owner's own leads on another tmux server while a
// sandbox Arbor runs on its own) is that session's business, not this
// restart's. The crew is read from Claude Code's files in the user's home,
// which a sandbox Arbor home shares, so only the lead tells them apart. Only
// :restart's own row list leaves them out (BeginRestartAll,
// BeginRestartProject), judged against every row: every other command still
// sees the row and refuses it as a lead's worker, and a restart of chosen
// agents (PlanRestartKeys) counts a chosen worker as left to its lead.
func withListedLeads(rows []RestartRow) []RestartRow {
	listed := map[string]bool{}
	for _, r := range rows {
		if !r.Worker {
			listed[r.Key] = true
		}
	}
	var out []RestartRow
	for _, r := range rows {
		if r.Worker && r.LeadKey != "" && !listed[r.LeadKey] {
			continue
		}
		out = append(out, r)
	}
	return out
}

// planRestartAll plans :restart over every project: the rows of the project
// the engine works on (and of Other, which belongs to no project) first, then
// each other project's, each planned in its own project.
func (m *State) planRestartAll(rows []RestartRow) *restartRun {
	return m.planRestartMany(rows, false)
}

func (m *State) planRestartMany(rows []RestartRow, leaveByHand bool) *restartRun {
	m.leavesByHand = leaveByHand
	defer func() { m.leavesByHand = false }()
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
		list := by[id]
		// An agent a close holds (or one waiting its turn in a project's
		// close) is left alone: a restart would cut its /close off. The
		// same check runs again before each step (restartFrom), for every
		// row alike (a close never takes a crew worker, so a worker is
		// never held in practice).
		kept := list[:0:0]
		for _, r := range list {
			if why := m.restartHold(r); why != "" {
				run.Skipped = append(run.Skipped, restartSkip{Name: r.Name, Project: r.Project, Why: common.CleanLine(why, 120)})
				continue
			}
			kept = append(kept, r)
		}
		by[id] = kept
	}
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
		run.Others = append(run.Others, part.Others...)
		run.ByHand = append(run.ByHand, part.ByHand...)
		run.Workers += part.Workers
	}
	return run
}

// BeginRestartProject is :restart with the cursor on a project's heading:
// the same plan, question and steps as :restart, over the agents of that one
// project (projectID; "" is Other, the agents in no project). name is the
// project's name as the pane says it. Every other project's agents are left
// out of the plan altogether, not listed as skipped.
func (m *State) BeginRestartProject(projectID, name string) tea.Cmd {
	return m.beginRestartProject(projectID, name, true)
}

func (m *State) beginRestartProject(projectID, name string, leaveByHand bool) tea.Cmd {
	if m.fold != nil {
		m.host.SetNotice("A pane is already open")
		return nil
	}
	var rows []RestartRow
	for _, r := range withListedLeads(m.host.RestartRows()) {
		if r.ProjectID == projectID {
			rows = append(rows, r)
		}
	}
	if m.listNotReadFor(rows) {
		m.host.SetNotice(agentListNotRead)
		return nil
	}
	run := m.planRestartMany(rows, leaveByHand)
	run.Scope = name
	if len(run.Items) == 0 {
		why := "No agent" + run.of() + " can be restarted right now"
		switch {
		case len(rows) == 0:
			why = common.CleanLine(name, 30) + " has no running agent to restart"
		case len(run.ByHand) > 0 && run.Workers == 0 && len(run.Skipped) == 0:
			why += " (" + run.byHandWords() + ")"
		case run.Workers > 0 && len(run.Skipped) == 0:
			why += " (" + common.Plural(run.Workers, "crew worker") + " belong to their leads)"
		case len(run.Skipped) > 0:
			ex := run.example()
			why += " (" + common.Plural(len(run.Skipped), "agent") + " skipped, for example " + ex.Name + ": " + ex.Why + ")"
		}
		if len(run.ByHand) > 0 && !strings.Contains(why, "left out") {
			why += "; " + run.byHandWords()
		}
		m.host.SetNotice(why)
		return nil
	}
	m.fold = &agentFold{Phase: foldReady, Mode: modeRestartAll, Restart: run}
	m.host.SetNotice(m.restartHint())
	return nil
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
		// The plan was made a while ago: it is restarted in the conversation
		// it is in now, read here, right before the stop.
		rows := m.host.RestartRows()
		conv, why := m.restartMeanwhile(it, rows)
		if why == "" && conv != "" && conv != it.Row.SessionID {
			var moved restartItem
			if moved, why = m.restartItemAs(it, conv); why == "" {
				it, run.Items[i] = moved, moved
			}
		}
		if other := m.restartOtherWindow(it); other != "" {
			run.Others = append(run.Others, restartOther{Name: it.Row.Name, Why: other, Planned: true})
			continue
		}
		// A lead that got workers since the plan is left alone.
		for _, cur := range rows {
			if why != "" {
				break
			}
			if cur.Key == it.Row.Key {
				if why = restartCrewWhy(cur); why == "" {
					why = m.restartBackgroundWhy(cur)
				}
				if why == "" {
					why = m.restartHold(cur) // a :close took it since the question
				}
				break
			}
		}
		if why == "" {
			// The start claim on its conversation (startclaim.go), until
			// handleRestartStep has written the answer: a w or R in another
			// window can't start it meanwhile, nor this restart one of theirs.
			why = m.claimStart(it.Row.SessionID, it.Row.Name)
			why = strings.TrimPrefix(why, it.Row.Name+" ")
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

// restartHolder is a Host that holds agents back from :restart: the shell
// does, for an agent a :close holds and one waiting its turn in a project's
// close (internal/app/close_restart.go).
type restartHolder interface {
	// RestartHold says why :restart must leave the agent of this row alone,
	// "" when nothing holds it.
	RestartHold(r RestartRow) string
}

// restartHold is the host's reason to leave the agent of this row out of a
// :restart (all, a project's or one by name), "" when the host has none.
// The stop a :close makes (StopLikeRestart) does not ask: it is that close's.
func (m *State) restartHold(r RestartRow) string {
	if h, ok := m.host.(restartHolder); ok {
		return h.RestartHold(r)
	}
	return ""
}

func (m *State) restartOtherWindow(it restartItem) string {
	conv := it.Row.SessionID
	if m.claimedElsewhere(conv) {
		return restartingElsewhere
	}
	if it.NodeID != "" {
		if n := m.host.Tree().Get(it.NodeID); n != nil && recordMovedOn(n, conv, it.Row.PID) {
			return restartedElsewhere
		}
	}
	if n := m.recordOfConversation(conv); n != nil && recordMovedOn(n, conv, it.Row.PID) {
		return restartedElsewhere
	}
	return ""
}

// restartMeanwhile is why the agent of item it can't be restarted because
// its record changed since the question (another window paused it, or a
// restart stopped it): said as what happened, not as a check that failed on
// a process that is gone. "" when its record still says it runs, with the
// conversation it is in now: the one its program's own files or report name
// (conversationNow), or the one its listing shows.
func (m *State) restartMeanwhile(it restartItem, rows []RestartRow) (conv, why string) {
	n := m.host.Tree().Get(it.NodeID)
	switch {
	case it.NodeID == "" || n == nil:
	case n.Paused && !n.StoppedByRestart:
		return "", "it was paused meanwhile (maybe in another window); w on its row brings it back"
	case n.StoppedByRestart:
		return "", "a restart stopped it meanwhile (maybe in another window); w or R brings it back"
	case !programs.ByRuntime(n.AgentRuntime).Learns(programs.ConversationListed):
		return m.conversationNow(n)
	}
	if !programs.ByRuntime(it.Row.Runtime).Learns(programs.ConversationListed) {
		return "", ""
	}
	for _, cur := range rows {
		if cur.Key != it.Row.Key {
			continue
		}
		if cur = m.CurrentProcess(cur); cur.PID == it.Row.PID {
			return cur.SessionID, ""
		}
		break
	}
	return "", ""
}

func (m *State) restartItemAs(it restartItem, conv string) (restartItem, string) {
	r := it.Row
	r.SessionID = conv
	now, why := m.restartItemFor(r)
	now.ProjectID = it.ProjectID
	if n := m.host.Tree().Get(now.NodeID); why == "" && n != nil && slices.Contains(m.conversationsOfOthers(n), conv) {
		why = "Arbor can't tell whose conversation " + conv + " is: another agent's record has it too"
	}
	if why == "" {
		why = m.otherCopyWhy(r)
	}
	if why == "" && programs.ByRuntime(r.Runtime).Learns(programs.ConversationListed) && !conversationSaved(conv, now.Dir) {
		why = "no saved transcript yet, so it can't be resumed"
	}
	return now, why
}
