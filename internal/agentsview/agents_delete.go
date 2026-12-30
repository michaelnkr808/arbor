package agentsview

import (
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// This file is the Agents view's half of d (delete an agent).
//
// The idea in plain words: d is one key for "this agent is over, take it off my
// list". The Agents view knows what a row is, so it decides what d can do on
// it (or says in a sentence why not). Every agent is an Arbor node or a tmux
// agent, and the Tree ends it (agentops/deleteagent.go); the shell hands the
// row over.

// DeleteAim is what d can do on the row under the cursor.
type DeleteAim int

const (
	// DeleteNothing: d refused, and the notice says why.
	DeleteNothing DeleteAim = iota
	// DeleteNode: an agent with a node in the tree (an Arbor agent, a session the
	// owner started in tmux, a paused agent, one a restart stopped): the Tree
	// ends it.
	DeleteNode
)

// deletedKeep is how long a deleted session is remembered, to ignore a poll that
// began before the delete.
const deletedKeep = time.Minute

// DeleteTarget says what d does on the row under the cursor, and the row. When
// it can do nothing it says why in the notice and returns DeleteNothing.
func (m *State) DeleteTarget() (DeleteAim, Row) {
	row, ok := m.CursorRow()
	if !ok {
		if m.agents.CursorKey != "" {
			m.host.SetNotice("The session under the cursor is gone")
		} else {
			m.host.SetNotice("Move onto an agent first")
		}
		return DeleteNothing, Row{}
	}
	if why := m.deleteRefusal(row); why != "" {
		m.host.SetNotice(why)
		return DeleteNothing, row
	}
	switch {
	case row.NodeID != "":
		return DeleteNode, row
	case row.Session != nil && m.tmuxNameOf(row.Session.ID) != "":
		return DeleteNode, row
	case row.Session == nil && row.TmuxName != "": // a Codex agent in tmux
		return DeleteNode, row
	}
	m.host.SetNotice("That's one of your own terminals, so Arbor leaves it alone")
	return DeleteNothing, row
}

// deleteRefusal is the plain reason d does nothing on this row, or "".
func (m *State) deleteRefusal(row Row) string {
	if why := m.CursorJumped("d"); why != "" {
		return why
	}
	switch {
	case row.Head:
		return "Move onto an agent first; this is a project heading"
	case row.ProjectID == RecentKey:
		return "That is a record of an agent that finished; there is nothing to delete"
	case row.WorkersGroup || row.FinishedGroup:
		return "That line stands for a lead's workers; delete the lead once they are finished"
	case row.Worker:
		return "A worker belongs to its lead and Arbor can't end it on its own; it ends when the lead is done with it"
	case row.Worktree != "":
		return "That is a worker's leftover folder; Arbor never removes worktrees"
	case IsStartingRow(row) || IsEndedRow(row) || IsLookingRow(row) || row.StartsAgain:
		return m.StartingWhy(row, "d")
	}
	if row.Session != nil {
		if n := m.liveWorkers(row.Session.ID); n > 0 {
			return common.CleanLine(m.agentName(*row.Session), 40) + " still has " + common.Plural(n, "worker") +
				" running. Delete it once they are finished (Arbor can't end a worker on its own)"
		}
	}
	return ""
}

// liveWorkers is how many of a lead's workers are running processes, the ones
// that would die with the lead (workerRunning). A worker that ended on a
// BLOCKED report is not counted: it waits in its transcript.
func (m *State) liveWorkers(leadID string) int {
	lead := m.agents.Crews[leadID]
	if !lead.IsLead() {
		return 0
	}
	n := 0
	for _, w := range lead.Workers {
		if workerRunning(w) {
			n++
		}
	}
	return n
}

// RowDeleted is d taking an agent of project off the list (a paused or
// stopped agent's row key is made from its project and node id). The cursor moves to a
// neighbour first (while the row is still there to measure from), and the
// session is dropped from the list at once; a poll that began before now is
// ignored for it, so a stale answer can't bring it back.
func (m *State) RowDeleted(project, nodeID, key, sessionID string) {
	if t := m.treeOf(project); len(m.starts.owed) > 0 && t != nil && t.Get(nodeID) != nil {
		_ = m.host.Workspace().DropOwedFirsts(project, t.Get(nodeID).Process.TmuxSession)
	}
	if k := m.agents.CursorKey; k != "" && (k == key || k == NodeRowKey(project, nodeID)) {
		m.moveCursorOff(k)
	}
	if sessionID == "" {
		return
	}
	if m.agents.Deleted == nil {
		m.agents.Deleted = map[string]time.Time{}
	}
	m.agents.Deleted[sessionID] = time.Now()
	kept := m.agents.Sessions[:0:0]
	for _, s := range m.agents.Sessions {
		if s.ID != sessionID {
			kept = append(kept, s)
		} else if s.PID > 1 {
			if m.agents.leftPanes == nil {
				m.agents.leftPanes = map[string]int{}
			}
			m.agents.leftPanes[s.ID] = s.PID
		}
	}
	m.agents.Sessions = kept
}

// moveCursorOff puts the cursor on the agent row next to the one with this key
// (the one below, else the one above, else the project's heading), so a delete
// leaves the cursor somewhere useful.
func (m *State) moveCursorOff(key string) {
	rows := m.AgentRows()
	at := -1
	for i, r := range rows {
		if r.Key == key {
			at = i
		}
	}
	if at < 0 {
		at = m.hiddenPlace(rows, key)
	}
	if at < 0 {
		return
	}
	pick := func(from, step int) int {
		for j := from; j >= 0 && j < len(rows); j += step {
			if r := rows[j]; r.Selectable() && !r.Head && r.ProjectID == rows[at].ProjectID && !r.WorkersGroup && !r.FinishedGroup && !r.Worker {
				return j
			}
		}
		return -1
	}
	j := pick(at+1, 1)
	if j < 0 {
		j = pick(at-1, -1)
	}
	if j < 0 { // nothing else in the project: its heading
		for i := at - 1; i >= 0; i-- {
			if rows[i].Head && rows[i].ProjectID == rows[at].ProjectID {
				j = i
				break
			}
		}
	}
	if j >= 0 {
		m.agents.Cursor, m.agents.CursorKey = j, rows[j].Key
	}
}

func (m *State) withoutLeftPanes(msg ClaudePollMsg) ([]claudecode.Session, map[string]bool) {
	a := &m.agents
	if msg.Err != nil {
		return msg.Sessions, nil
	}
	clean := msg.Tmux.Ok && (!msg.Tmux.ServerRead || msg.Tmux.Server != "")
	placed := map[string]int{}
	if clean {
		for _, s := range a.Sessions {
			if s.PID > 1 && a.TmuxNames[s.ID] != "" {
				placed[s.ID] = s.PID
			}
		}
	}
	named := map[string]bool{}
	var out []claudecode.Session
	var left map[string]bool
	for _, s := range msg.Sessions {
		named[s.ID] = true
		unplaced := msg.Tmux.Names[s.ID] == ""
		pid, kept := a.leftPanes[s.ID]
		switch {
		case kept && pid == s.PID && (!clean || unplaced):
		case kept && clean:
			delete(a.leftPanes, s.ID)
			out = append(out, s)
			continue
		case !kept && clean && unplaced && s.PID > 1 && placed[s.ID] == s.PID:
			if a.leftPanes == nil {
				a.leftPanes = map[string]int{}
			}
			a.leftPanes[s.ID] = s.PID
		default:
			out = append(out, s)
			continue
		}
		if left == nil {
			left = map[string]bool{}
		}
		left[s.ID] = true
	}
	if clean {
		for id := range a.leftPanes {
			if !named[id] {
				delete(a.leftPanes, id)
			}
		}
	}
	return out, left
}

func withoutLeftEvents(events []common.AgentEvent, left map[string]bool) []common.AgentEvent {
	if len(left) == 0 {
		return events
	}
	var out []common.AgentEvent
	for _, ev := range events {
		if id, ok := programs.ClaudeKeyID(ev.Key); ok && left[id] {
			continue
		}
		out = append(out, ev)
	}
	return out
}

// withoutDeleted drops, from a poll's list, the sessions the owner deleted
// after that poll began. Older entries are forgotten.
func (m *State) withoutDeleted(sessions []claudecode.Session, began time.Time) []claudecode.Session {
	if len(m.agents.Deleted) == 0 {
		return sessions
	}
	for id, at := range m.agents.Deleted {
		if time.Since(at) > deletedKeep {
			delete(m.agents.Deleted, id)
		}
	}
	var out []claudecode.Session
	for _, s := range sessions {
		if at, gone := m.agents.Deleted[s.ID]; gone && at.After(began) {
			continue
		}
		out = append(out, s)
	}
	return out
}
