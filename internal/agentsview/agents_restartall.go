package agentsview

import (
	"github.com/michaelnkr808/arbor/internal/programs"
)

// This file is what :restart reads from the Agents view (agentops/restartall.go
// decides and acts).
//
// The idea in plain words: :restart wants "every agent Arbor lists, in every
// project, with the facts that say whether it can be stopped and brought back".
// Those facts (which pane, which process, which folder, whether it is idle)
// live here, so this one function hands them over as plain rows. It decides
// nothing and changes nothing.

// recordWord is a runtime word as a new record saves it: a known program's
// own word ("" is Claude Code's "claude"), and any other word as given, so a
// record of a program Arbor does not know never carries Claude's. A word
// shown or handed out goes through programs.Shown instead.
func recordWord(saved string) string {
	if k := programs.ByRuntime(saved); k.Known() {
		return k.Runtime
	}
	return saved
}

// RestartRow is one listed agent (or one row that stands for an agent) with the
// facts :restart needs.
type RestartRow struct {
	Key       string
	Name      string
	ProjectID string // "" for Other
	Project   string
	Runtime   string // tree.RuntimeClaude or tree.RuntimeCodex
	Worker    bool   // a crew worker (it belongs to its lead)
	// LeadKey is a worker's lead's row key, "" for any other row: :restart
	// leaves out the workers of a lead it does not list (agentops
	// planRestartAll).
	LeadKey string
	// State is the agent's state word ("idle", "working", "needs-you", ...);
	// for a row with no process it is that row's own word ("paused", "starting").
	State string
	// NodeRow is a row with no process: a paused agent or one stopped by a restart.
	NodeRow bool
	// Startup is set while the agent sits on a startup question (folder trust,
	// Code Mode) and has no conversation yet.
	Startup bool
	// OwnHost is set when the agent runs in the tmux session Arbor itself runs
	// in. :restart still skips it: it would start it again under its session's
	// name, which is Arbor's. Typing into it is ruled by Arbor's own pane alone
	// (State.OwnPane; app's autopilotUsable).
	OwnHost bool
	// LiveWorkers is how many of a lead's crew workers are still running (the
	// count d uses; a worker that ended on a BLOCKED report is not running).
	// Workers run inside their lead's process, so a lead with any is never
	// restarted.
	LiveWorkers int
	// CrewUnreadable is set when Arbor knows it could not read this lead's
	// workers (a bad worker file), so LiveWorkers can't be trusted. An agent
	// with no crew at all does not have it.
	CrewUnreadable bool

	ListID    string // the Agents view's session id (what a node's ClaudeID is)
	SessionID string // the conversation id claude --resume continues
	Cwd       string
	TmuxName  string
	Pane      string // the pane the agent is listed in
	PID       int
	ProcStart string
	Outside   bool // an agent Arbor did not start (found running in tmux)
	NotIdle   string
	Unread    bool
	Ends      bool
	Elsewhere error
}

// OwnTmuxSession is the tmux session Arbor itself runs in, "" outside tmux or
// when it is not known yet. No agent in it is ever ended or restarted.
func (m *State) OwnTmuxSession() string { return m.agents.OwnSession }

// RestartRows lists every agent of every project (and Other), crew workers and
// Codex agents included so the caller can say why they are skipped. Terminal
// sessions Arbor can't open and the finished-agent history are left out.
func (m *State) RestartRows() []RestartRow {
	names := map[string]string{"": "Other"}
	var rows []Row
	for _, r := range m.treeRows() {
		if r.Head {
			names[r.ProjectID] = r.Name
			continue
		}
		rows = append(rows, r)
	}
	names[m.host.Project().ID] = m.host.ProjectName()
	var out []RestartRow
	for _, r := range rows {
		if r.Header || r.FinishedGroup || r.WorkersGroup || r.ProjectID == RecentKey || r.Key == "" {
			continue
		}
		e := RestartRow{Key: r.Key, Name: r.Name, ProjectID: r.ProjectID, Project: names[r.ProjectID], Runtime: programs.Shown(r.Runtime), TmuxName: r.TmuxName}
		switch {
		case r.NodeID != "": // paused, or stopped by a restart
			e.NodeRow, e.State, e.Runtime = true, r.State, programs.Shown(r.RecordRuntime) // its own word, cleaned
			if r.StartsAgain {
				e.State = StartingState
			}
		case r.Worker:
			e.Worker, e.State, e.LeadKey = true, treeState(r), r.LeadKey
		case programs.ByRuntime(r.Runtime).Learns(programs.ConversationOwnFolder), programs.ByRuntime(r.Runtime).Learns(programs.ConversationNamed):
			k := programs.ByRuntime(r.Runtime)
			e.State, e.ListID, e.Cwd = treeState(r), r.TmuxName, r.PaneDir
			for _, p := range m.panesOf(k) {
				if p.Name == r.TmuxName {
					e.Pane, e.NotIdle, e.Unread = p.PaneID, p.NotIdle, p.Unread
				}
			}
		case r.Session != nil:
			s := *r.Session
			if r.Dim && r.TmuxName == "" {
				continue // a terminal session Arbor can't open: not a listed agent
			}
			e.State, e.ListID, e.SessionID, e.Cwd = treeState(r), s.ID, s.SessionID, s.Cwd
			e.PID, e.Pane, e.Elsewhere = s.PID, m.agents.TmuxPanes[s.ID], s.Parked.Elsewhere
			if o := r.Outside; o != nil {
				e.Outside, e.PID, e.ProcStart, e.SessionID, e.Cwd, e.Pane = true, o.PID, o.ProcStart, o.SessionID, o.Cwd, o.Pane
			} else {
				e.ProcStart = m.agents.restore.starts[s.ID]
			}
			e.Startup = r.TmuxName != "" && m.OnStartupPrompt(r.TmuxName)
			e.LiveWorkers = m.liveWorkers(s.ID)
			e.CrewUnreadable = m.agents.Crews[s.ID].Err != nil
		case IsStartingRow(r): // started in tmux, not listed by Claude Code yet: :restart says so (StartingWords)
			e.State = StartingState
			if r.StartLate {
				e.State = StartLateState
			}
		case r.TmuxName != "": // on the trust or Code Mode question
			e.State, e.Startup = r.State, r.Warn
		default:
			continue
		}
		e.OwnHost = e.TmuxName != "" && e.TmuxName == m.agents.OwnSession
		if o := r.Outside; o != nil && o.TmuxSession != "" && o.TmuxSession == m.agents.OwnSession {
			e.OwnHost = true
		}
		out = append(out, e)
	}
	return out
}
