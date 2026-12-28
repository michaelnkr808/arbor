package agentsview

import (
	"path/filepath"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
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
	// SessionID, Cwd, Pane and PanePID are filled too (Outside stays false): the Tree
	// matches its node by them and keeps what a restore needs (restore, R2).
	Outside     bool
	PID         int
	ProcStart   string
	SessionID   string
	Cwd         string
	Pane        string
	PanePID     int
	PaneStart   string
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
	StartedConv                 string
	// What Arbor started it with, saved on its node for a restore: permission
	// prompts skipped, the model ("" for the default) and the folder.
	StartedSkip       bool
	StartedSkipChosen bool
	StartedModel      string
	StartedDir        string
	// The identity it was started with and its effort and permission mode
	// ("" for a plain start).
	StartedRole, StartedEffort, StartedPermission string
	// StartedFlags are the owner's extra flags it was started with ("" for none).
	StartedFlags              string
	StartedLost, SessionFlags string
	// StartedAsked is the name the start was asked to take (tree.Node.AskedName),
	// "" when this window's start record does not know it.
	StartedAsked string
	// SessionBegan is when the tmux session of an agent of a program tracked
	// by its row key was created (CodexPane.Created).
	SessionBegan time.Time
	// StartedReport is the report this window's start gave that very pane
	// and process (tmuxdesk Desk.ReportOf), zero when it gave none.
	StartedReport   tmuxdesk.Report
	ListedPane      string
	ListedPanePID   int
	ListedPaneStart string
	ListedPaneArgv  []string
	RunsConv        string
	Below           tracking.Pane
	Proven          tracking.ProvenStart
	LiveModel       string
	LiveModelAt     time.Time
	LiveConv        string
	LiveConvBegan   time.Time
	LiveReadAt      time.Time
	ByHand          bool
	StartedFrom     string
	ShownModel      string
	ShownPID        int
	ShownUnsent     bool
	TellsSwitch     bool
	SwitchedTo      string
	SwitchedAt      time.Time
	ShownConv       string
	ShownConvFrom   string
	ShownConvPID    int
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
			if r.Outside == nil {
				e.SessionFlags = m.agents.TmuxFlags[r.Session.ID]
			}
			switch {
			case w.journal != "" && r.Outside == nil:
				// This window's start record of this very process (origin
				// row 3, its pane and its process): what it was started with is
				// what its record keeps.
				st := m.agents.Started[w.journal]
				e.StartedHere, e.StartedPane, e.StartedPID = true, st.Pane, st.PID
				e.StartedStart, e.StartedServer, e.StartedConv = st.Start, st.Server, st.Conv
				e.StartedModel, e.StartedDir, e.StartedSkip, e.StartedSkipChosen = st.Model, st.Dir, st.Skip, st.SkipChosen
				e.StartedFrom = st.ModelFrom
				e.StartedRole, e.StartedEffort, e.StartedPermission = st.Role, st.Effort, st.Permission
				e.StartedFlags, e.StartedLost, e.StartedAsked = st.Flags, st.Lost, st.Asked
			case w.marks != nil && r.Outside == nil:
				// Started by Arbor, proven by its marks (origin row 4), with no
				// record yet: what it was launched with is what a record keeps.
				rec := w.marks
				e.StartedHere, e.StartedPane, e.StartedPID = true, rec.Pane, rec.PID
				e.StartedSkip, e.StartedModel, e.StartedDir = rec.Launch.Skip, rec.Launch.Model, rec.Cwd
				e.StartedRole, e.StartedEffort, e.StartedPermission = rec.Role, rec.effort(), rec.Launch.Permission
				e.StartedFlags, e.StartedAsked = rec.Flags, rec.Asked
			}
		case programs.ByRuntime(r.Runtime).Tracking == programs.TrackByRowKey:
			e.Runtime, e.ID, e.Worktree = programs.ByRuntime(r.Runtime).Runtime, r.TmuxName, r.PaneDir
			m.startedByKey(&e)
			e.ShownModel, e.ShownPID = m.shownInPane(r.TmuxName)
			if programs.ByRuntime(r.Runtime).ScreenModel == programs.ScreenModelUntilSent {
				e.ShownModel, e.ShownPID, e.ShownUnsent = m.pickedOnScreen(r.Key)
			}
		case r.TmuxName != "": // started in tmux, not listed by Claude Code yet
		default:
			continue // a worker folder or something else with no agent in it
		}
		e.LiveModel, e.LiveModelAt = m.liveModel(r.Key, e.Runtime)
		of := m.agents.ModelsOf[r.Key]
		e.LiveConv, e.LiveConvBegan, e.LiveReadAt = of.conversation, of.began, of.read
		if set, ok := m.agents.ModelsSet[r.Key]; ok {
			e.TellsSwitch, e.SwitchedTo, e.SwitchedAt = true, set.name, set.at
		}
		out[project] = append(out[project], e)
	}
	return out
}

func (m *State) shownInPane(name string) (string, int) {
	for _, p := range m.agents.BasicPanes {
		if p.Name == name && p.Model != "" && p.proc > 1 {
			return nameAtLevel(p.Model, p.level), p.proc
		}
	}
	return "", 0
}

func (m *State) liveModel(key, runtime string) (string, time.Time) {
	name, at := m.agents.Models[key], m.agents.ModelsAt[key]
	if name == "" || at.IsZero() || programs.ByRuntime(runtime).Limited() || workspace.CheckProgramModel(programs.ByRuntime(runtime).ID, name) != "" {
		return "", time.Time{}
	}
	return name, at
}

// panesOf are the listed panes of agents of program k: Codex's own list for
// Codex, OpenCode's own list for OpenCode, the panes of the programs with
// partial or basic support that run k for any other.
func (m *State) panesOf(k programs.Kind) []CodexPane {
	if k.IsCodex() {
		return m.agents.CodexPanes
	}
	if k.IsOpenCode() {
		return m.agents.OpenCodePanes
	}
	var out []CodexPane
	for _, p := range m.agents.BasicPanes {
		if programs.ByRuntime(p.Runtime).ID == k.ID {
			out = append(out, p)
		}
	}
	return out
}

func (m *State) programPane(k programs.Kind, session string) string {
	if !k.Known() {
		return ""
	}
	for _, p := range m.panesOf(k) {
		if p.Name == session && p.PaneID != "" {
			return p.PaneID
		}
	}
	return ""
}

// startedByKey fills in, on the entry of an agent of a program tracked by its
// row key, when its tmux session began and, when this window's start record is of that
// very pane and program, what it was started with: its record is written
// then, as a Claude Code agent's is, so a later start knows its folder,
// model, effort and permission choice. Only a program that learns its
// conversation from its own files is recorded this way.
func (m *State) startedByKey(e *TreeEntry) {
	k := programs.ByRuntime(e.Runtime)
	if !k.Learns(programs.ConversationOwnFolder) && !k.Learns(programs.ConversationNamed) {
		return
	}
	var pane CodexPane
	for _, p := range m.panesOf(k) {
		if p.Name == e.TmuxName {
			pane = p
		}
	}
	e.SessionBegan, e.ByHand, e.RunsConv, e.Below = pane.Created, pane.byHand, pane.runsConv, pane.below
	e.ShownConv, e.ShownConvFrom, e.ShownConvPID = pane.shown, pane.shownFrom, pane.proc
	if pane.PaneID != "" && pane.PanePID > 1 {
		e.ListedPane, e.ListedPanePID, e.ListedPaneStart, e.ListedPaneArgv = pane.PaneID, pane.PanePID, pane.PaneStart, pane.PaneArgv
	}
	st, ok := m.agents.Started[e.TmuxName]
	if !ok || st.Ended || st.Pane == "" || st.Pane != pane.PaneID || programs.ByProgram(st.Program).ID != k.ID {
		m.provenByKey(e, k, pane)
		return
	}
	e.StartedHere, e.StartedPane, e.StartedPID = true, st.Pane, st.PID
	e.StartedStart, e.StartedServer = st.Start, st.Server
	e.StartedModel, e.StartedDir, e.StartedSkip, e.StartedSkipChosen = st.Model, st.Dir, st.Skip, st.SkipChosen
	e.StartedFrom = st.ModelFrom
	e.StartedEffort, e.StartedAsked, e.StartedConv = st.Effort, st.Asked, st.Conv
	e.StartedRole = st.Role
	if m.desk != nil {
		e.StartedReport, _ = m.desk.ReportOf(st.Pane, st.PID)
	}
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
	case countsScreen(programs.ByRuntime(r.Runtime)) && (r.State == string(CodexWorking) || r.Rank == RankQuiet):
		return string(claudecode.StateWorking)
	case countsScreen(programs.ByRuntime(r.Runtime)) && (r.State == string(CodexIdle) || r.Asked):
		return string(claudecode.StateIdle)
	case countsScreen(programs.ByRuntime(r.Runtime)):
		return ""
	case programs.ByRuntime(r.Runtime).State == programs.StateFromScreen && r.Rank == RankIdle:
		return string(claudecode.StateIdle)
	case programs.ByRuntime(r.Runtime).State == programs.StateFromScreen:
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
