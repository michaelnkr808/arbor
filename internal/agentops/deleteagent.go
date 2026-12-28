package agentops

import (
	"context"
	"errors"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is d on an agent: delete it.
//
// The idea in plain words: "delete" means "this agent is over, take it off my
// list, and never offer it back". It ends the agent's own process (one agent,
// nothing else), forgets the agent, and leaves its worktree and branch alone,
// because the owner may still want that work. Three kinds of agent need three
// different ways to end:
//
//   - an agent Arbor started in tmux: the same checked stop a pause uses
//     (StopStartedAgent: only the pane, process and session Arbor recorded);
//   - a Claude session the owner started in tmux: the same polite SIGTERM to
//     its recorded process that w uses (OutsideStop), never its pane;
//   - an agent that is not running (paused, or stopped by a restart): there is
//     nothing to end, so it is only forgotten;
//   - a record of a program Arbor doesn't know: nothing of it is ever ended; it
//     is forgotten only when ps and tmux, asked right then, find none of its
//     processes running and its pane gone.
//
// Forgetting marks the node "ended by you", which is what keeps a restart from
// offering it back (restore.go), and ends it as a record in the tree.

// deleteKind says what y will do.
type deleteKind int

const (
	deleteForget  deleteKind = iota // nothing runs: only forget the agent
	deleteStarted                   // an agent Arbor started in tmux: the checked stop
	deleteOutside                   // a session the owner started: SIGTERM to its process
	deleteUnseen
	deleteEnded
	deleteEndedGone
)

// agentDelete is the question d asked, kept until y or any other key answers.
// It records which process the question is about, and y acts on exactly that.
type agentDelete struct {
	NodeID string
	Name   string
	Kind   deleteKind
	// The tmux session, pane and pane process Arbor recorded (deleteStarted).
	Session string
	Pane    string
	PID     int
	// The Claude process and its start time (deleteOutside).
	ClaudePID   int
	ClaudeStart string
	// Unrecorded: Arbor has no record of starting this agent, and its node does
	// not follow the process either (an agent in an Arbor worktree whose record
	// was lost). The process is found from the listing and proved the same way
	// an adopted one is; the question is the stronger one.
	Unrecorded bool
	Resumed    bool
	Below      recordedProc
	Quit       programs.Quit
	Runtime    string
	Found      foundProcess
}

type foundProcess struct {
	tmuxdesk.FoundAgent
	PaneStart string
	Start     string
}

type QuitTry struct {
	Entered bool
	Quit    bool
	Why     string
}

type StartedQuitter interface {
	QuitStartedAgent(ctx context.Context, session, pane string, pid int, q programs.Quit) (string, QuitTry, error)
}

type AgentFinder interface {
	FindAgent(ctx context.Context, session, pane, runtime string) (found tmuxdesk.FoundAgent, why string, err error)
	EndFoundAgent(ctx context.Context, session, pane, runtime string, found tmuxdesk.FoundAgent) (QuitTry, error)
}

type QuitChecker interface {
	QuitBlocked(ctx context.Context, session, pane string, pid int, q programs.Quit) string
}

// deleteDoneMsg is the answer of ending the agent, before it is forgotten.
type deleteDoneMsg struct {
	NodeID  string
	Project string // the project whose tree holds the node (MsgProject)
	Kind    deleteKind
	Stop    string // what happened to a tmux agent ("was stopped", "had already ended")
	Err     error  // the stop was refused or failed: nothing was forgotten
	Warn    string // the agent was put back from beside Arbor, with this warning
	Ended   *endedStop
	Quit    programs.Quit
	Try     QuitTry
	Shell   bool
	Noted   string
}

// BeginDeleteAgent is d on an agent node: say why not, or ask "Delete ...?
// y/n". The app has pointed the cursor at the agent's node first.
func (m *State) BeginDeleteAgent() tea.Cmd {
	n := m.host.CursorNode()
	if m.fold != nil {
		m.host.SetNotice(m.paneRefusal())
		return nil
	}
	d, why := m.planDelete(n)
	if why != "" {
		m.host.SetNotice(why)
		return nil
	}
	if d.Kind == deleteUnseen {
		m.host.SetNotice("Checking whether " + d.Name + " still runs...")
		return m.checkUnseen(n, d, false)
	}
	if d.foundByPane() {
		m.host.SetNotice("Checking which process " + d.Name + " is...")
		return m.checkFound(n, d)
	}
	m.stopNode, m.stopName, m.agentDel, m.stopProject = n.ID, d.Name, &d, m.host.Project().ID
	return nil
}

// planDelete works out what d would do to a node, or says why it can't.
func (m *State) planDelete(n *tree.Node) (agentDelete, string) {
	if why := m.backgroundOnly(n); why != "" && (n.Paused || n.StoppedByRestart) {
		return agentDelete{}, why
	}
	if n == nil || n.Type != tree.NodeAgent {
		return agentDelete{}, "Only an agent can be deleted this way"
	}
	d := agentDelete{NodeID: n.ID, Name: agentName(n)}
	switch {
	case n.Status == tree.StatusKilled || n.Status == tree.StatusFolded || n.EndedByYou:
		return d, "That agent has ended already, so there is nothing to delete"
	case m.book().restoring[n.ID]:
		return d, "It is being restored right now; try again in a moment"
	case n.Paused || n.StoppedByRestart:
		d.Kind = deleteForget
		return d, ""
	case tracking.FollowsNothing(n):
		d.Kind = deleteUnseen
		return d, ""
	case !programs.ByRuntime(n.AgentRuntime).Allows(programs.Delete):
		return d, programs.ByRuntime(n.AgentRuntime).Rule(programs.Delete).Reason // no process of it is ever stopped
	case n.Outside:
		return m.planDeleteOutside(n, d)
	case tracking.IdentityUnknown(n): // written while ps could not read its process: a poll reads it first
		return d, tracking.UnknownIdentityWords
	case n.Process.TmuxSession != "" && n.Process.TmuxPane != "" && n.Process.TmuxPID > 0 && m.belowShellWhy(n) == "":
		if why := m.followsEnded(n); why != "" {
			return d, why
		}
		return m.planDeleteStarted(n, d)
	}
	if d, ok, why := m.planDeleteUnrecorded(n, d); ok || why != "" {
		return d, why
	}
	if d, ok, why := m.planDeleteFound(n, d); ok || why != "" {
		return d, why
	}
	return d, noProcessWords
}

const noProcessWords = "Arbor has no record of starting this agent and can't tell which process it is, so it can't end it. Show it with Enter and quit it there"

type unseenCheckMsg struct {
	NodeID  string
	Project string
	Delete  agentDelete
	Process tree.Process
	Confirm bool
	Why     string
}

type recordedProc struct {
	pid   int
	start string
}

func recordedProcs(p tree.Process) []recordedProc {
	paneStart := p.PaneStart
	if paneStart == "" {
		paneStart = p.ClaudeStart
	}
	var out []recordedProc
	seen := map[recordedProc]bool{}
	for _, proc := range []recordedProc{{p.TmuxPID, paneStart}, {p.AgentPID, p.AgentStart}, {p.ClaudePID, p.ClaudeStart}, {p.ReplacedPID, p.ReplacedStart}} {
		if proc.pid > 1 && !seen[proc] {
			seen[proc] = true
			out = append(out, proc)
		}
	}
	return out
}

func (m *State) checkUnseen(n *tree.Node, d agentDelete, confirm bool) tea.Cmd {
	readPS, readPanes := m.host.ProcessReader(), m.host.PaneReader()
	reason := programs.ByRuntime(n.AgentRuntime).Rule(programs.Delete).Reason
	msg := unseenCheckMsg{NodeID: n.ID, Project: m.host.Project().ID, Delete: d, Process: n.Process, Confirm: confirm}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
		defer cancel()
		msg.Why = unseenRuns(ctx, msg.Process, reason, readPS, readPanes)
		return msg
	}
}

func unseenRuns(ctx context.Context, p tree.Process, reason string, readPS func([]int) (map[int]string, map[int]bool), readPanes func(context.Context) ([]TmuxPane, error)) string {
	if procs := recordedProcs(p); len(procs) > 0 {
		pids := make([]int, len(procs))
		for i, proc := range procs {
			pids[i] = proc.pid
		}
		starts, asked := readPS(pids)
		for _, proc := range procs {
			if asked[proc.pid] && starts[proc.pid] != "" && (proc.start == "" || claudecode.SameProcess(proc.pid, proc.start, claudecode.FromTable(starts))) {
				return reason + ". It still runs: quit it in its pane, then d forgets it"
			}
		}
		for _, proc := range procs {
			if !asked[proc.pid] {
				return "Arbor couldn't ask ps whether its process " + strconv.Itoa(proc.pid) + " still runs; try again in a moment"
			}
		}
	}
	if p.TmuxPane == "" && p.TmuxSession == "" {
		return ""
	}
	panes, err := readPanes(ctx)
	if err != nil {
		return "Arbor couldn't ask tmux whether its pane is still open (" + common.CleanLine(err.Error(), 100) + "); try again in a moment"
	}
	for _, x := range panes {
		if p.TmuxPane != "" && x.Pane == p.TmuxPane || p.TmuxPane == "" && x.Session == p.TmuxSession {
			return reason + ". Its tmux pane is still open: quit it there, then d forgets it"
		}
	}
	return ""
}

func (m *State) handleUnseenCheck(msg unseenCheckMsg) {
	n := m.host.Tree().Get(msg.NodeID)
	if n == nil {
		return
	}
	prefix := ""
	if msg.Confirm {
		prefix = "Not deleted: "
	}
	if c := m.host.CursorNode(); !msg.Confirm && (c == nil || c.ID != n.ID || m.agentDel != nil || m.fold != nil) {
		return
	}
	now, why := m.planDelete(n)
	switch {
	case why != "":
		m.host.SetNotice(prefix + common.CleanLine(why, 160))
		return
	case now != msg.Delete || n.Process != msg.Process:
		m.host.SetNotice(prefix + "that agent changed while Arbor checked it; press d again")
		return
	case msg.Why != "":
		m.host.SetNotice(prefix + common.CleanLine(msg.Why, 160))
		return
	case msg.Confirm:
		m.finishDelete(n, "")
		return
	}
	d := msg.Delete
	m.host.SetNotice("")
	m.stopNode, m.stopName, m.agentDel, m.stopProject = n.ID, d.Name, &d, m.host.Project().ID
}

// planDeleteUnrecorded handles an agent with no record of its process: the
// Agents view may still list it as a session Arbor did not start, running in a
// pane on tmux. It is only ended when that listing proves the process (the live
// card, its pane and its pid), the folder is the one the node works in, and the
// session is not the one Arbor runs in. ok is false, with no reason, when there
// is nothing to go on (the caller gives the general refusal).
func (m *State) planDeleteUnrecorded(n *tree.Node, d agentDelete) (agentDelete, bool, string) {
	var e *AgentEntry
	for _, x := range m.host.ProjectAgents() {
		if x.Key == agentKey(n) {
			x := x
			e = &x
		}
	}
	if e == nil || !e.Outside || e.Worker || !tracking.ListsByProcess(e.Runtime) {
		return d, false, ""
	}
	own := m.host.OwnTmuxSession()
	switch {
	case e.PID <= 1 || e.ProcStart == "" || e.Pane == "" || e.PanePID <= 1 || e.TmuxSession == "":
		return d, false, ""
	case own != "" && e.TmuxSession == own:
		return d, false, inOwnSessionWords
	case n.WorktreePath != "" && !sameFolder(realOrClean(e.Cwd), realOrClean(n.WorktreePath)):
		return d, false, "Arbor can't confirm which running agent this is (its folder doesn't match what Arbor recorded), so nothing was ended"
	}
	if why := m.host.OutsideStopRefusal(tracking.Probe(e.PID, e.ProcStart)); why != "" {
		return d, false, why
	}
	d.Kind, d.ClaudePID, d.ClaudeStart, d.Unrecorded = deleteOutside, e.PID, e.ProcStart, true
	return d, true, ""
}

const inOwnSessionWords = "That agent runs in the tmux session Arbor is in, so Arbor leaves it alone; quit it there, or start agents in a session of their own (or with c) for Arbor to stop them"

func (d agentDelete) foundByPane() bool {
	return d.Kind == deleteStarted && d.Unrecorded
}

func (d agentDelete) planned() agentDelete {
	if d.foundByPane() {
		d.PID, d.Found = 0, foundProcess{}
	}
	return d
}

func (m *State) planDeleteFound(n *tree.Node, d agentDelete) (agentDelete, bool, string) {
	if tracking.ListsByProcess(n.AgentRuntime) {
		return d, false, ""
	}
	k := programs.ByRuntime(n.AgentRuntime)
	if d.Resumed = m.belowShellWhy(n) != ""; n.Outside || n.Process.TmuxPane != "" && !d.Resumed {
		return d, false, ""
	}
	key := agentKey(n)
	var e *AgentEntry
	for _, x := range m.host.ProjectAgents() {
		if x.Key == key {
			x := x
			e = &x
		}
	}
	if e == nil || e.Outside || e.Worker || e.TmuxName == "" {
		return d, false, ""
	}
	src := m.host.SideSource(key, maxSideTail)
	recorded := firstNonEmpty(n.WorktreePath, n.ClaudeCwd)
	own := m.host.OwnTmuxSession()
	switch {
	case src.ListedPane == "" || src.Folder == "":
		return d, false, ""
	case own != "" && e.TmuxName == own:
		return d, false, inOwnSessionWords
	case recorded != "" && !sameFolder(realOrClean(src.Folder), realOrClean(recorded)):
		return d, false, "Arbor can't confirm which running agent this is (its folder doesn't match what Arbor recorded), so nothing was ended"
	}
	d.Kind, d.Session, d.Pane, d.Unrecorded, d.Quit, d.Runtime = deleteStarted, e.TmuxName, src.ListedPane, true, k.Quit(), n.AgentRuntime
	if d.Resumed {
		d.Below = recordedProc{pid: e.Below.First.PID, start: e.Below.First.Start}
		if n.Process.TmuxPID == d.Below.pid && n.Process.ClaudeStart != "" && e.RunsConv != n.ResumeID {
			d.Below.start = n.Process.ClaudeStart
		}
	}
	return d, true, ""
}

type foundCheckMsg struct {
	NodeID  string
	Project string
	Delete  agentDelete
	Found   foundProcess
	Why     string
}

func (m *State) checkFound(n *tree.Node, d agentDelete) tea.Cmd {
	finder, ok := m.host.(AgentFinder)
	if !ok {
		m.host.SetNotice(noProcessWords)
		return nil
	}
	readPS := m.host.ProcessReader()
	msg := foundCheckMsg{NodeID: n.ID, Project: m.host.Project().ID, Delete: d}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
		defer cancel()
		msg.Found, msg.Why = findProcess(ctx, d, finder, readPS)
		return msg
	}
}

func findProcess(ctx context.Context, d agentDelete, finder AgentFinder, readPS func([]int) (map[int]string, map[int]bool)) (foundProcess, string) {
	cant := func(why string) (foundProcess, string) {
		return foundProcess{}, "Arbor can't confirm which running agent this is (" + why + "), so nothing was ended"
	}
	found, why, err := finder.FindAgent(ctx, d.Session, d.Pane, d.Runtime)
	switch {
	case err != nil:
		return foundProcess{}, "Arbor couldn't read which process runs in its pane (" + common.CleanLine(err.Error(), 60) + "); try again in a moment"
	case found.Stopped:
		return foundProcess{}, "Its agent is stopped and acts on nothing until it is continued, so nothing was ended: continue it first, then press d again"
	case why != "":
		return cant(why)
	}
	starts, asked := readPS([]int{found.PanePID, found.PID})
	for _, pid := range []int{found.PanePID, found.PID} {
		switch {
		case !asked[pid]:
			return foundProcess{}, "Arbor couldn't ask ps about process " + strconv.Itoa(pid) + " in its pane; try again in a moment"
		case starts[pid] == "":
			return cant("the process in its pane has ended")
		}
	}
	if d.Resumed && (found.PID != d.Below.pid || d.Below.start != "" && !claudecode.SameProcess(found.PID, d.Below.start, claudecode.FromTable(starts))) {
		return foundProcess{}, "The program below its shell now is not the one Arbor has on record, so nothing was ended: quit it in its own pane, then press d again"
	}
	return foundProcess{FoundAgent: found, PaneStart: starts[found.PanePID], Start: starts[found.PID]}, ""
}

func (m *State) handleFoundCheck(msg foundCheckMsg) {
	n := m.host.Tree().Get(msg.NodeID)
	if n == nil {
		return
	}
	if c := m.host.CursorNode(); c == nil || c.ID != n.ID || m.agentDel != nil || m.fold != nil {
		return
	}
	now, why := m.planDelete(n)
	switch {
	case why != "":
		m.host.SetNotice(common.CleanLine(why, 160))
		return
	case now != msg.Delete:
		m.host.SetNotice("That agent changed while Arbor checked it; press d again")
		return
	case msg.Why != "":
		m.host.SetNotice(common.CleanLine(msg.Why, 160))
		return
	}
	d := msg.Delete
	d.PID, d.Found = msg.Found.PanePID, msg.Found
	m.host.SetNotice("")
	m.stopNode, m.stopName, m.agentDel, m.stopProject = n.ID, d.Name, &d, m.host.Project().ID
}

// planDeleteOutside checks a session the owner started: it must be the live
// process Arbor recorded, alone in its conversation.
func (m *State) planDeleteOutside(n *tree.Node, d agentDelete) (agentDelete, string) {
	if why := m.host.OutsideStopRefusal(n); why != "" {
		return d, why
	}
	if n.Process.ClaudePID <= 1 || n.Process.ClaudeStart == "" {
		return d, "Arbor has not recorded which process this agent is yet; try again in a moment"
	}
	d.Kind, d.ClaudePID, d.ClaudeStart = deleteOutside, n.Process.ClaudePID, n.Process.ClaudeStart
	return d, ""
}

// planDeleteStarted checks an agent Arbor started: the agent listed now must
// be in the tmux pane Arbor recorded. (The stop itself checks the session, pane
// and process id again inside tmux.)
func (m *State) planDeleteStarted(n *tree.Node, d agentDelete) (agentDelete, string) {
	if src := m.host.SideSource(agentKey(n), maxSideTail); src.ListedPane == "" || src.ListedPane != n.Process.TmuxPane {
		return d, "Arbor can't confirm which running agent this is (its tmux pane doesn't match what Arbor recorded), so nothing was ended"
	}
	d.Kind, d.Session, d.Pane, d.PID = deleteStarted, n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID
	d.Quit = programs.ByRuntime(n.AgentRuntime).Quit()
	return d, ""
}

// agentDeletePrompt is the question for the status bar. It says what y ends, and
// that the worktree and branch stay.
func (m *State) agentDeletePrompt() string {
	d := m.agentDel
	q := "Delete " + d.Name + "? y/n"
	if d.Resumed {
		q = d.Name + " was resumed by hand below a shell in its tmux pane. Delete it? y/n"
	} else if d.Found.Shell {
		q = "Arbor has no record of starting " + d.Name + "; it found its process below a shell in its tmux pane. Delete it? y/n"
	} else if d.foundByPane() {
		q = "Arbor has no record of starting " + d.Name + "; it found its process in its own tmux pane. Delete it? y/n"
	} else if d.Unrecorded {
		q = "Arbor has no record of starting " + d.Name + ". End it and take it off the list? Its conversation stays saved. y/n"
		if n := m.host.Tree().Get(d.NodeID); n != nil && n.WorktreePath != "" {
			q += " (only its agent process ends; its worktree and branch are kept)"
		}
		return q
	}
	switch d.Kind {
	case deleteForget, deleteUnseen:
		q += " (it is not running; this only forgets it"
	case deleteOutside:
		q += " (started outside Arbor: only its agent process ends, your terminal stays"
	case deleteStarted:
		if d.Found.Shell && d.Quit.Set() {
			q += " (types " + d.Quit.Typed + ", its own quit, and stops only its agent process if it does not quit; your terminal stays"
		} else if d.Found.Shell {
			q += " (only its agent process ends, your terminal stays"
		} else if d.Quit.Set() {
			q += " (types " + d.Quit.Typed + ", its own quit, and ends its pane only if it does not quit"
		} else {
			q += " (ends the agent"
		}
	case deleteEnded:
		q += " (it has ended: this closes its ended pane and forgets it"
	case deleteEndedGone:
		q += " (it has ended: this only forgets it; the shell you opened in its session stays"
	}
	if n := m.host.Tree().Get(d.NodeID); n != nil && n.WorktreePath != "" {
		q += "; its worktree and branch are kept"
	}
	q += ")"
	if n := m.host.Tree().Get(d.NodeID); n != nil && n.ClaudeState == "working" && (d.Kind == deleteOutside || d.Kind == deleteStarted) {
		q += " It is in the middle of a turn."
	}
	return q
}

// agentDeleteKey answers the question: only y deletes.
func (m *State) agentDeleteKey(msg tea.KeyMsg) tea.Cmd {
	d := *m.agentDel
	m.agentDel, m.stopNode, m.stopName, m.stopProject = nil, "", "", ""
	if d.Kind == deleteEnded || d.Kind == deleteEndedGone {
		return m.endedDeleteKey(msg, d)
	}
	if msg.String() != "y" || m.host.CursorNode().ID != d.NodeID {
		m.host.SetNotice("Not deleted")
		return nil
	}
	n := m.host.Tree().Get(d.NodeID)
	if n == nil {
		return nil
	}
	// Plan again: a poll may have changed what the node is since the question.
	// The new plan must be the very same kind of delete about the very same
	// process, or nothing is touched.
	now, why := m.planDelete(n)
	if why != "" || now != d.planned() {
		if why == "" {
			why = "that agent is a different process now than the one asked about"
		}
		m.host.SetNotice("Not deleted: " + common.CleanLine(why, 160))
		return nil
	}
	switch d.Kind {
	case deleteForget:
		m.finishDelete(n, "")
		return nil
	case deleteOutside:
		return m.deleteOutsideRun(d)
	case deleteStarted:
		return m.deleteStartedRun(d)
	case deleteUnseen:
		m.host.SetNotice("Deleting " + d.Name + "...")
		return m.checkUnseen(n, d, true)
	case deleteEnded, deleteEndedGone:
	}
	return nil
}

// deleteStartedRun ends the tmux agent Arbor started, the way a pause does: a
// pane shown beside Arbor is put back first, then the checked stop.
func (m *State) deleteStartedRun(d agentDelete) tea.Cmd {
	host, project := m.host, m.host.Project().ID
	host.SetNotice("Deleting " + d.Name + "...")
	finder, canFind := host.(AgentFinder)
	readPS := host.ProcessReader()
	noted, _ := m.noteStop(host.Tree().Get(d.NodeID), stopNote{For: stopToDelete})
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), foldTimeout)
		defer cancel()
		out := deleteDoneMsg{NodeID: d.NodeID, Project: project, Kind: d.Kind, Quit: d.Quit, Shell: d.Found.Shell, Noted: noted}
		if d.foundByPane() {
			why := noProcessWords
			if canFind {
				var now foundProcess
				if now, why = findProcess(ctx, d, finder, readPS); why == "" && now != d.Found {
					why = "its pane runs another process now than the one Arbor asked about"
				}
			}
			if why != "" {
				out.Err = errors.New(why)
				return out
			}
		}
		if err := host.PutBackShown(ctx, d.Pane); err != nil {
			// A warning (only the window's layout was not restored) means the
			// agent is back, so the delete goes on; the notice tells the owner.
			var w interface{ IsWarning() bool }
			if !errors.As(err, &w) || !w.IsWarning() {
				out.Err = errors.New("could not put the agent back from beside Arbor (" + common.CleanLine(err.Error(), 100) + ")")
				return out
			}
			out.Warn = common.CleanLine(err.Error(), 100)
		}
		if d.foundByPane() {
			out.Stop = WasStopped
			out.Try, out.Err = finder.EndFoundAgent(ctx, d.Session, d.Pane, d.Runtime, d.Found.FoundAgent)
			return out
		}
		if q, ok := host.(StartedQuitter); ok && d.Quit.Set() {
			out.Stop, out.Try, out.Err = q.QuitStartedAgent(ctx, d.Session, d.Pane, d.PID, d.Quit)
			return out
		}
		if d.Quit.Typed != "" && d.Quit.NotYet != "" {
			out.Try.Why = "Arbor did not type " + d.Quit.Typed + ": " + d.Quit.NotYet
		}
		out.Stop, out.Err = host.StopStartedAgent(ctx, d.Session, d.Pane, d.PID)
		return out
	}
}

// deleteOutsideRun sends SIGTERM to the owner's own Claude process, after the
// Agents view checks again that it is the process Arbor recorded.
func (m *State) deleteOutsideRun(d agentDelete) tea.Cmd {
	host, project := m.host, m.host.Project().ID
	host.SetNotice("Deleting " + d.Name + "...")
	noted, _ := m.noteStop(host.Tree().Get(d.NodeID), stopNote{For: stopToDelete})
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
		defer cancel()
		return deleteDoneMsg{NodeID: d.NodeID, Project: project, Kind: d.Kind, Noted: noted, Err: host.OutsideStop(ctx, d.ClaudePID, d.ClaudeStart)}
	}
}

// handleDeleteDone forgets the agent once its process is over. A refused stop
// forgets nothing: the agent is still running and still listed.
func (m *State) handleDeleteDone(msg deleteDoneMsg) tea.Cmd {
	defer m.stopAnswered(msg.Noted)
	if msg.Ended != nil {
		return m.handleEndedStop(msg)
	}
	n := m.host.Tree().Get(msg.NodeID)
	if n == nil {
		return nil
	}
	name := agentName(n)
	if msg.Err != nil {
		m.host.SetNotice("Not deleted: " + name + ": " + common.CleanLine(msg.Err.Error(), 160) + "; nothing else was touched")
		m.host.LogEvent("Agent " + common.Quoted(name) + ": delete refused (" + common.CleanLine(msg.Err.Error(), 100) + ")")
		return nil
	}
	extra := ""
	if msg.Warn != "" {
		extra = " It was put back from beside Arbor, but " + msg.Warn + "."
	}
	if msg.Shell && !msg.Try.Quit {
		switch {
		case msg.Try.Entered:
			extra += " It did not quit with its own " + msg.Quit.Typed + ", so Arbor stopped its process."
		case msg.Try.Why != "":
			extra += " " + msg.Try.Why + ", so it stopped its process."
		}
	}
	if msg.Kind == deleteOutside || msg.Shell {
		extra += " Only its agent process ended, your terminal is as it was."
	}
	if stopResultOf(msg.Stop) == stopStopped && !msg.Try.Quit && !msg.Shell {
		switch {
		case msg.Try.Entered:
			extra += " It did not quit with its own " + msg.Quit.Typed + ", so Arbor ended its pane."
		case msg.Try.Why != "":
			extra += " " + msg.Try.Why + ", so it ended its pane."
		}
	}
	m.finishDelete(n, extra)
	return nil
}

// finishDelete forgets an agent whose process is over (or never ran): it is
// marked ended by you, so a restart never offers it back, it ends as a record
// in the tree, and its row leaves the list. The worktree and the branch are
// not touched.
func (m *State) finishDelete(n *tree.Node, extra string) {
	t := m.host.Tree()
	name, worktree, branch := agentName(n), n.WorktreePath, n.WorktreeBranch
	key := agentKey(n)
	// The list first: it works out where the cursor goes while the row is still
	// there, and drops the session at once so a stale answer can't bring it back.
	m.host.AgentDeleted(m.host.Project().ID, n.ID, key, n.ClaudeID)

	m.dropStopsOf(n)
	n.EndedByYou = true
	n.Paused, n.StoppedByRestart, n.Outside, n.Kept = false, false, false, true
	tracking.Unadopt(n) // Outside was cleared above already
	tracking.ClearProcess(n)
	n.ResumeID = "" // nothing may resume a deleted agent
	m.dropReportOf(n)
	n.ReportAs, n.ReportOwn, n.ReportUnread, n.ResumeReported = "", false, false, false
	_ = t.MarkClaudeRemoved(n.ID)
	delete(m.book().seenAlive, n.ID)
	delete(m.book().seenServer, n.ID)

	m.host.Persist()
	note := "Deleted " + name + "."
	log := "Agent " + common.Quoted(name) + " deleted"
	if worktree != "" {
		note += " Its worktree and branch " + branch + " are kept."
		log += ": " + branch + " kept, folder " + worktree + " kept"
	}
	m.host.LogEvent(log)
	m.host.SetNotice(strings.TrimSpace(note + extra))
}
