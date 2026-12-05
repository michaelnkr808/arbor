package agentsview

import (
	"path/filepath"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is what the agentops package uses of the Agents view.
//
// The idea in plain words: the Tree shows the project's agents as nodes, but
// the knowledge of what an agent is doing, which pane it lives in and whether
// it may be typed into stays here. So the Tree does not copy any of it.
//
// Nothing here changes how the Agents view behaves.

// rowsViewActive reports whether the view that shows agent rows, the Agents
// view, is the one on screen. Answering and the screen preview only work then.
func (m *State) rowsViewActive() bool {
	return m.host.View() == common.ViewAgents
}

// treeRows is the rows laid out with every project and every lead's workers
// open, so a node of the Tree can always find its row.
func (m *State) treeRows() []Row {
	a := &m.agents
	was := a.openAll
	a.openAll = true
	defer func() { a.openAll = was }()
	return m.agentRowsWith(false)
}

// ---- the agents of each project ----

// TreeEntry is one agent of a project as the Tree shows it: a Claude
// Code or Codex agent, or a worker under its lead.
type TreeEntry struct {
	Key       string // the row key; the Tree remembers it on the node
	ParentKey string // a worker's lead; "" for an agent
	Worker    bool
	Runtime   string // tree.RuntimeClaude or tree.RuntimeCodex
	ID        string // the Claude Code session id, the Codex tmux name, "" before it is listed
	Name      string
	State     string // "working", "needs-you", "idle", "done", "failed", "stopped" or ""
	Worktree  string // the folder it works in, "" when unknown (a review is matched on it)
	TmuxName  string
	// An agent Arbor did not start, found running in tmux (agents_outside.go).
	// SessionID is the conversation it is in now, Cwd its folder, PanePID the
	// pane's first process, Branch the branch of the linked worktree it is in.
	// For an agent Arbor started that is listed in a tmux pane, PID, ProcStart,
	// SessionID, Cwd and Pane are filled too (Outside stays false): the Tree
	// matches its node by them and keeps what a restore needs (restore, R2).
	Outside     bool
	PID         int
	ProcStart   string
	SessionID   string
	Cwd         string
	Pane        string
	PanePID     int
	TmuxSession string
	Branch      string
	// StartedHere is set on an agent Arbor started in this run, and on one
	// whose start left Arbor's marks (recognisedAgent, agents_outside.go) and
	// that has no record yet: the tree records its tmux session, pane and pid,
	// so it stays Arbor's own after a restart.
	StartedHere bool
	StartedPane string
	StartedPID  int
	// StartedStart and StartedServer are that process's start time and tmux
	// server, as read right after the start ("" when not read).
	StartedStart, StartedServer string
	// What Arbor started it with, saved on its node for a restore: permission
	// prompts skipped, the model ("" for the default) and the folder.
	StartedSkip  bool
	StartedModel string
	StartedDir   string
	// The identity it was started with and its effort and permission mode
	// ("" for a plain start).
	StartedRole, StartedEffort, StartedPermission string
	// StartedFlags are the owner's extra flags it was started with ("" for none).
	StartedFlags string
}

// TreeEntries lists the open project's agents in the order the Agents view
// shows them (a lead before its workers). It is the same filing rule as the
// Agents view: the rows under this project's heading. Terminal sessions Arbor
// can't open, worktree folders with no worker, Arbor's own nodes and the
// finished-agent history are left out.
func (m *State) TreeEntries() []TreeEntry {
	return m.TreeEntriesByProject()[m.host.Project().ID]
}

// TreeEntriesByProject is TreeEntries for every project at once (the rows are
// laid out once), by project id. Other has no project and is left out.
func (m *State) TreeEntriesByProject() map[string][]TreeEntry {
	out := map[string][]TreeEntry{}
	f := m.readWhoFacts()
	for _, r := range m.treeRows() {
		if r.ProjectID == "" || r.ProjectID == RecentKey || r.Head || r.Header || r.Dim || r.NodeID != "" {
			continue
		}
		project := r.ProjectID
		e := TreeEntry{Key: r.Key, Name: r.Name, State: treeState(r), TmuxName: r.TmuxName, Runtime: tree.RuntimeClaude}
		switch {
		case r.Worker:
			e.Worker, e.ParentKey, e.Worktree = true, r.LeadKey, r.Worktree
		case r.Session != nil:
			w := m.whoOf(f, *r.Session)
			// The project the tables give it (tracking.ProjectOf): an agent
			// Arbor started the owner filed under another project (m) is
			// drawn there, but its record is its own project's.
			if w.project != "" && w.startedByArbor() {
				project = w.project
			}
			e.ID, e.Name = r.Session.ID, m.nameOf(w, *r.Session)
			e.Worktree = m.worktreeFor(*r.Session, m.host.ClaudeNodeIn(project, r.Session.ID))
			if o := r.Outside; o != nil {
				e.Outside, e.PID, e.ProcStart, e.SessionID, e.Cwd = true, o.PID, o.ProcStart, o.SessionID, o.Cwd
				e.Pane, e.PanePID, e.TmuxSession, e.Branch = o.Pane, o.PanePID, o.TmuxSession, o.Branch
			} else if r.TmuxName != "" {
				m.ownFacts(&e, *r.Session) // agents_restore.go
			}
			switch {
			case w.journal != "" && r.Outside == nil:
				// This window's start record of this very process (origin
				// row 3, its pane and its process): what it was started with is
				// what its record keeps.
				st := m.agents.Started[w.journal]
				e.StartedHere, e.StartedPane, e.StartedPID = true, st.Pane, st.PID
				e.StartedStart, e.StartedServer = st.Start, st.Server
				e.StartedModel, e.StartedDir, e.StartedSkip = st.Model, st.Dir, st.Skip
				e.StartedRole, e.StartedEffort, e.StartedPermission = st.Role, st.Effort, st.Permission
				e.StartedFlags = st.Flags
			case w.marks != nil && r.Outside == nil:
				// Started by Arbor, proven by its marks (origin row 4), with no
				// record yet: what it was launched with is what a record keeps.
				rec := w.marks
				e.StartedHere, e.StartedPane, e.StartedPID = true, rec.Pane, rec.PID
				e.StartedSkip, e.StartedModel, e.StartedDir = rec.Launch.Skip, rec.Launch.Model, rec.Cwd
				e.StartedRole, e.StartedEffort, e.StartedPermission = rec.Role, rec.effort(), rec.Launch.Permission
				e.StartedFlags = rec.Flags
			}
		case r.Runtime == runtimeCodex:
			e.Runtime, e.ID, e.Worktree = tree.RuntimeCodex, r.TmuxName, r.PaneDir
		case r.TmuxName != "": // started in tmux, not listed by Claude Code yet
		default:
			continue // a worker folder or something else with no agent in it
		}
		out[project] = append(out[project], e)
	}
	return out
}

// treeState is a row's state as the words a node mirrors.
func treeState(r Row) string {
	needsYou := r.Warn && r.Rank == RankNeedsYou
	switch {
	case needsYou:
		return string(claudecode.StateNeedsYou)
	case r.Worker && r.Rank == RankWorking:
		return string(claudecode.StateWorking)
	case r.Worker:
		return string(claudecode.StateDone)
	case r.Session != nil:
		return string(r.Session.State)
	case r.Runtime == runtimeCodex && r.Rank == RankIdle:
		return string(claudecode.StateIdle)
	case r.Runtime == runtimeCodex:
		return string(claudecode.StateWorking)
	}
	return ""
}

// SameFolder reports whether two folders are the same place.
func SameFolder(a, b string) bool {
	return a != "" && b != "" && filepath.Clean(a) == filepath.Clean(b)
}

// ---- answer mode ----

// EndAnswerMode ends answer mode. The shell calls it whenever the view changes,
// so an A pressed in one view can never leave a digit armed in another.
func (m *State) EndAnswerMode() { m.agents.Answer.Mode = answerMode{} }

// AnswerModeOn reports whether answer mode (A) is waiting for its digit.
func (m *State) AnswerModeOn() bool { return m.agents.Answer.Mode.On }
