package agentsview

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the desk part of the Agents view: Claude Code agents that live
// in tmux sessions.
//
// The idea in plain words: the owner runs one Claude Code agent per tmux
// session. Claude Code can say which process each agent is; tmux can say
// which process each pane started. Following a process up through its
// parents until it reaches a pane tells Arbor which tmux session an agent
// lives in, so the row can carry the session's name and enter can jump there.
// The only thing read from a pane's screen is the selected agent's preview
// (agents_preview.go); it stays in memory.
//
// Starting agents is in agents_picker.go.

// EnableDesk gives the model its tmux helper. Without it (in tests
// that do not need tmux) no agent is mapped to a session and nothing in this
// file talks to tmux.
func (m *State) EnableDesk(d *tmuxdesk.Desk) {
	m.desk = d
	m.sidebar = nil
	m.GuardParked(d)
	if d != nil {
		m.sidebar = tmuxdesk.NewSidebar(d)
	}
}

// ---- messages ----

// AgentStartedMsg is the result of starting an agent in a new tmux session.
type AgentStartedMsg struct {
	Name       string // the final session name (tmux adds a suffix on a clash)
	Skip       bool   // it was started with permission prompts skipped
	SkipChosen bool   `json:",omitempty"`
	ProjectID  string // the project it was started for
	// Model is the model it was started on ("" for the program's default) and
	// Dir the folder it was started in; both are saved on its node so a restore
	// after a restart can repeat them (agents_restore.go).
	Model     string
	ModelFrom string
	Dir       string
	// Role is the identity it was started with, and Effort and Permission its
	// effort and permission mode; "" for a plain start.
	Role, Effort, Permission string
	// Flags are the owner's extra flags for claude, in tmuxdesk.JoinFlags form.
	Flags string
	Lost  string // the flags among them its start note could not keep, by name
	Pane  string // the pane tmux made for it and the process in it, as tmux said
	PID   int
	// Start and Server are that process's start time and its tmux server
	// (Identifier), "" when not read.
	Start, Server string
	Program       string
	Conv          string
	Began         time.Time
	// FirstMessage, for a Codex agent, is the role's prompt that still has to
	// be typed into it as its first message (see sendFirstMessageCmd).
	FirstMessage string
	PromptCut    bool // the first message was cut to fit
	LinesCut     string
	// Requested is the session name asked for (the real one is name, and is
	// empty when the start failed).
	Requested string
	Err       error
	// Runtime is the program the agent runs ("" means Claude); Wt, when set, is
	// the worktree it was started in, so its tree node can be made (agents_branch.go).
	Runtime string
	Wt      *WorktreeMade
	// Snapshot is the time an agent branch's snapshot was taken ("15:04:05"),
	// and SnapWarn what the snapshot warned about; both are for the notice.
	Snapshot, SnapWarn string
	CopyAsked          string `json:",omitempty"`
	// SpecialistRequest is the id of the approved request this agent was
	// started for (agents_specialists.go), "" for any other start.
	SpecialistRequest string
	first             *FirstMessage
	late, plain       bool
	SpecialistAttempt string
	RulesLeft         string
	PickNote          string
	Worker            *WorkerStarted
}

// ---- mapping agents to tmux sessions ----

// GiveIDs fills in an id for each session that has none. Claude Code gives a
// short id to some sessions only; a session in a terminal can have just its
// long conversation id (and a process id). Every map in this package is keyed
// by the short id, so without this all terminal sessions would share the key
// "". The made-up id is never passed to claude.
//
// Two processes can run one conversation (a claude --resume of it in another
// terminal while Arbor's agent runs it). They must not share an id: every
// map, row and record would take them for one agent. One keeps
// "term-<conversation>": a process Arbor started (its pid is in started),
// else the one with the lowest pid, so the choice is the same on every poll;
// each other copy gets its pid added.
func GiveIDs(sessions []claudecode.Session, started map[int]bool) {
	first := map[string]int{} // conversation id -> the session that keeps the plain id
	for i, s := range sessions {
		if s.ID != "" || s.SessionID == "" {
			continue
		}
		if j, ok := first[s.SessionID]; !ok || keepsPlainID(s, sessions[j], started) {
			first[s.SessionID] = i
		}
	}
	for i := range sessions {
		s := &sessions[i]
		switch {
		case s.ID != "":
		case s.SessionID != "" && first[s.SessionID] != i:
			s.ID = "term-" + s.SessionID + "-pid" + strconv.Itoa(s.PID)
			if s.PID <= 0 {
				s.ID = "term-" + s.SessionID + "-" + strconv.Itoa(i)
			}
		case s.SessionID != "":
			s.ID = "term-" + s.SessionID
		case s.PID > 0:
			s.ID = "term-pid" + strconv.Itoa(s.PID)
		default:
			s.ID = "term-" + strconv.Itoa(i) // neither id: its place in the list
		}
	}
}

// keepsPlainID reports whether session a, rather than b, keeps its
// conversation's plain id: a process Arbor started wins, then the lower pid (a
// session with no pid loses). Only pids are compared, so the answer is the
// same on every poll.
func keepsPlainID(a, b claudecode.Session, started map[int]bool) bool {
	if sa, sb := started[a.PID], started[b.PID]; sa != sb {
		return sa
	}
	switch {
	case a.PID > 0 && b.PID > 0:
		return a.PID < b.PID
	default:
		return a.PID > 0 && b.PID <= 0
	}
}

// startedPIDs is the processes of the agents Arbor started this run.
func startedPIDs(started map[string]StartedAgent) map[int]bool {
	out := map[int]bool{}
	for _, st := range started {
		if st.PID > 1 {
			out[st.PID] = true
		}
	}
	return out
}

// tmuxResult is what one poll learned from tmux.
type tmuxResult struct {
	Ok    bool              // false when tmux could not be asked: keep the old answer
	Names map[string]string // Claude session id -> tmux session name
	Panes map[string]string // Claude session id -> the tmux pane it runs in (such as "%12")
	// PanePIDs is the pane's own first process for each of them: for an agent
	// Arbor did not start it is recorded with the pane (agents_outside.go).
	PanePIDs map[string]int
	Active   map[string]int64
	Sizes    map[string]string
	// Projects is the @arbor-project option of each agent's session: the
	// project id Arbor started it for (see tmuxdesk.ProjectOption).
	Projects map[string]string
	// Flags is the @arbor-flags option of each agent's session: the owner's
	// extra flags in JoinFlags form, for the agents that have some.
	Flags map[string]string
	// MCP is the @arbor-mcp option of each agent's pane: the fingerprint of
	// the list of Arbor's MCP servers it was started with, for the agents
	// that have one (tmuxdesk.MCPOption; mcp_old.go).
	MCP map[string]tmuxdesk.MCPRecord
	// MCPTools is "1" or "0" for the same agents: whether that start handed
	// them Arbor's own tools (absent when the pane does not say).
	MCPTools map[string]string
	// PaneMCP is the same record for every pane that has one, by the name of
	// its tmux session, for the agents Claude Code does not list (Codex,
	// OpenCode, Muse Code): a poll's look works out what each would get now.
	PaneMCP map[string]paneMCP
	Asked   map[string]string
	Own     string          // the tmux session Arbor runs in; "" when unknown (the old answer is kept)
	Live    map[string]bool // names of the tmux sessions that exist; nil when not asked or it failed
	// Throwaway holds the ids of the listed sessions that Arbor started as its
	// own child process (the summary copy, agents_trust.go); the poll drops them.
	Throwaway map[string]bool
	// Server is the running tmux server's start time and pid ("" when none
	// runs); ServerRead says tmux answered that question.
	Server     string
	ServerRead bool
	// Marked says a pane carries Arbor's @arbor-origin mark: an Arbor window
	// shows an agent beside itself, and the poll reads whose it is (tmuxdesk
	// ShownOrigins). Any session, Arbor's own too: a second Arbor window in
	// this window's tmux session shows its agent there (case "shown beside a second window" in agent-tracking.md). What
	// this window shows itself still wins (withShownElsewhere).
	Marked bool
}

// unlistedAfter is how long a session that Arbor started may stay unknown to
// Claude Code before the row says so (it is probably waiting on a prompt).
const unlistedAfter = 15 * time.Second

// StartedAgent is a tmux session that Arbor started during this run.
type StartedAgent struct {
	At         time.Time
	Began      time.Time
	Skip       bool // started with permission prompts skipped
	SkipChosen bool
	ProjectID  string // the project it was started for
	// Pane, PID and Program are what Arbor recorded when it started the
	// session (tmux's own answer): the pane to read once and, on a trust
	// dialog, to show. Empty when tmux did not say.
	Pane    string
	PID     int
	Program string
	// Start and Server are as on AgentStartedMsg.
	Start, Server string
	Conv          string
	// Model and Dir are as on AgentStartedMsg.
	Model     string
	ModelFrom string
	Dir       string
	// Role, Effort and Permission are as on AgentStartedMsg.
	Role, Effort, Permission string
	// Flags and Lost are as on AgentStartedMsg.
	Flags, Lost string
	// Asked is the name the start was asked to take (AgentStartedMsg.Requested),
	// written once on the agent's record (tree.Node.AskedName). A start again
	// (NoteRestarted) leaves it empty: it never changes the record's.
	Asked string
	// ProbedAt is when the last read of the pane was sent; Trust is set when
	// that read showed the folder trust dialog and Startup when it showed a
	// startup question Arbor can pass to the owner (Claude's Code Mode
	// question). Both are read again until they clear.
	ProbedAt time.Time
	Trust    bool
	Startup  bool
	// ShellOnly is set while its pane holds only its shell (the agent quit
	// inside a wrapper shell, or was stopped there): the record is kept for a
	// start again but shows no row (markShellOnly).
	ShellOnly bool
	RanPID    int
	RanStart  string
	Ended     bool
	PaneDead  bool
	PaneGone  bool
}

// OnStartupPrompt reports whether an agent Arbor started is, as far as the last
// read of its pane showed, sitting on a startup question (the folder trust
// dialog or the Code Mode question). Such an agent has no conversation yet, so
// it must not be dropped for lacking one.
func (m *State) OnStartupPrompt(tmuxName string) bool {
	st, ok := m.agents.Started[tmuxName]
	return m.codexAsksAtStart(tmuxName) || ok && tmuxName != "" && !st.Ended && (st.Trust || st.Startup)
}

// askTmux maps every interactive session that has a process id to the tmux
// session hosting it. It takes one snapshot of the panes and one of the
// process table, however many sessions there are. It runs inside the poll
// command (a goroutine), never in Update.
//
// knownOwn is the own session found earlier: it is asked for once per run and
// kept when a later question fails. started are the names Arbor started, whose
// existence is checked so their entries can end with the session.
func askTmux(ctx context.Context, desk *tmuxdesk.Desk, sessions []claudecode.Session, knownOwn string, started []string) tmuxResult {
	if desk == nil || !desk.Available() {
		return tmuxResult{}
	}
	res := tmuxResult{Ok: true, Names: map[string]string{}, Panes: map[string]string{}, PanePIDs: map[string]int{}, Active: map[string]int64{}, Sizes: map[string]string{}, Projects: map[string]string{}, Flags: map[string]string{}, MCP: map[string]tmuxdesk.MCPRecord{}, MCPTools: map[string]string{}, Asked: map[string]string{}, Own: knownOwn}
	if start, _, noted, err := desk.ServerStartNotes(ctx); err == nil { // which server: a restart replaces it (agents_restore.go)
		res.Server, res.ServerRead = start, true
		// A session arbor attach looks after for a viewer from another
		// computer (tmuxdesk/statusnote.go): its bar is shown while someone
		// at this computer is on it and hidden while only viewers are, and
		// put back when no live viewer is left (one that died without doing
		// it, say). The same list-sessions says which sessions, so there is
		// no extra call when there is nothing to do. A read-only Desk (arbor
		// report) skips it.
		desk.HealStatus(ctx, noted)
	}
	if desk.InTmux() {
		if res.Own == "" {
			if own, found, err := desk.OwnSession(ctx); err == nil && found {
				res.Own = own
			}
		}
		desk.FocusKey(ctx) // read once and cached: the hints name the owner's own key
	}
	owners, ownersErr := desk.PaneOwnerInfo(ctx)
	if ownersErr == nil {
		res.PaneMCP = paneMCPOf(owners)
	}
	if len(started) > 0 {
		if list, err := desk.Sessions(ctx); err == nil {
			res.Live = map[string]bool{}
			for _, sess := range list {
				res.Live[sess.Name] = true
			}
		}
	}
	var wanted []claudecode.Session
	anyPID := false
	for _, s := range sessions {
		anyPID = anyPID || s.PID > 1
		if s.PID > 1 {
			wanted = append(wanted, s)
		}
	}
	if !anyPID {
		return res
	}
	parents, err := desk.ParentTable(ctx)
	if err != nil {
		return tmuxResult{}
	}
	res.Throwaway = ownChildren(ctx, desk, parents, sessions)
	wanted = slices.DeleteFunc(wanted, func(s claudecode.Session) bool { return res.Throwaway[s.ID] })
	if len(wanted) == 0 {
		return res
	}
	if ownersErr != nil {
		return tmuxResult{}
	}
	for _, o := range owners {
		if o.Marked {
			res.Marked = true
		}
	}
	listed := map[int]bool{} // the process ids of every listed session
	for _, s := range sessions {
		listed[s.PID] = true
	}
	for _, s := range wanted {
		// A claude started by another listed claude (the helper agents of a
		// lead run that way) is not an agent of its own tmux session.
		if tmuxdesk.HasAncestor(parents, s.PID, listed) {
			continue
		}
		if panePID, owner, ok := tmuxdesk.ResolvePanePID(owners, parents, s.PID); ok {
			res.Names[s.ID] = owner.Session
			res.PanePIDs[s.ID] = panePID
			res.Active[s.ID] = owner.Active
			res.Sizes[s.ID] = owner.Size
			if owner.PaneID != "" {
				res.Panes[s.ID] = owner.PaneID
			}
			if owner.Project != "" {
				res.Projects[s.ID] = owner.Project
			}
			if owner.Flags != "" {
				res.Flags[s.ID] = owner.Flags
			}
			if owner.MCP.Print != "" {
				res.MCP[s.ID] = owner.MCP
				if owner.MCPTools != "" {
					res.MCPTools[s.ID] = owner.MCPTools
				}
			}
			if owner.Asked != "" {
				res.Asked[s.ID] = owner.Asked
			}
		}
	}
	return res
}

// tmuxNameOf is the tmux session hosting a session, or "".
func (m *State) tmuxNameOf(id string) string { return m.agents.TmuxNames[id] }

// agentName is what a session is called on screen: the name table of the
// tracking design (tracking.NameOf, origin.go nameOf). A name the owner gave
// it wins; then the agent's record's own name; then the name Arbor started it
// under; then its home session's name when it is alone there; else Claude's
// own name for it. An automatic title Claude made up never replaces the tmux
// name, and the session an agent is shown beside never names it.
func (m *State) agentName(s claudecode.Session) string { return m.nameOf(m.whoIs(s), s) }

// StartedWithSkip reports whether Arbor started this tmux session with
// permission prompts skipped, during this run.
func (m *State) StartedWithSkip(name string) bool {
	return m.agents.Started[name].Skip
}

func (m *State) runsSkipping(k programs.Kind, name, pane string, pid int) bool {
	if k.Launch().SkipFlag == "" {
		return false
	}
	if st, ok := m.agents.Started[name]; ok && (st.Pane == "" || pane == "" || st.Pane == pane) {
		return st.Skip
	}
	if m.host == nil {
		return false
	}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range p.Tree.State().Nodes {
			if n.Type != tree.NodeAgent || n.Process.TmuxSession != name || n.Paused || n.StoppedByRestart || n.EndedByYou || n.Status == tree.StatusKilled || n.Status == tree.StatusFolded {
				continue
			}
			if pane != "" && n.Process.TmuxPane == pane && (pid <= 1 || n.Process.TmuxPID <= 1 || n.Process.TmuxPID == pid) {
				return n.SkipPermissions
			}
		}
	}
	return false
}

func (m *State) tagSkip(row *Row, k programs.Kind, pane string, pid int) {
	if m.runsSkipping(k, row.TmuxName, pane, pid) {
		row.Tag = "skip"
	}
}

// forgetGoneAgents drops the entries of started sessions that tmux no longer
// has, so the tag and the "not listed" row live only as long as the agent.
// live is nil when tmux could not be asked; then nothing is dropped. began is
// when the poll that produced live started: an agent that started after that
// can't be in live, so it is not gone, just newer than the answer.
func (a *agentsState) forgetGoneAgents(live map[string]bool, began time.Time) {
	if live == nil {
		return
	}
	for name := range a.Started {
		if !live[name] && !a.startedAfter(name, began) {
			delete(a.Started, name)
		}
	}
}

// startedPane is a start record as a poll read it: its name, the pane Arbor
// started it in and when (a record written since is another start), and,
// once checked, what tmux and ps said of it now.
type startedPane struct {
	Name, Pane  string
	At          time.Time
	Read        tmuxdesk.PaneRead
	RanPID      int
	RanStart    string
	Gone, Alive bool
	PaneGone    bool
}

// shellCandidates are the start records that may stand for an agent that quit
// inside a wrapper shell: in a pane Arbor knows and older than unlistedAfter
// (an agent still starting is never one). Whether Claude Code lists it is the
// poll's own answer (onlyShells), so the row of an agent that just quit is
// hidden on the first poll that no longer lists it. Read on the screen thread
// for the poll.
func (a *agentsState) shellCandidates() []startedPane {
	var out []startedPane
	for _, name := range a.startedNames() {
		st := a.Started[name]
		if st.Pane != "" && time.Since(st.At) > unlistedAfter {
			out = append(out, startedPane{Name: name, Pane: st.Pane, At: st.At, RanPID: st.RanPID, RanStart: st.RanStart})
		}
	}
	return out
}

// onlyShells checks the candidates whose session this poll's listing still
// does not name: Read is tmux's answer about the pane (tmuxdesk
// ReadPane). It runs in the poll's goroutine.
func onlyShells(ctx context.Context, desk *tmuxdesk.Desk, tm tmuxResult, cands []startedPane, ps claudecode.ProcStartFunc) []startedPane {
	if desk == nil || !tm.Ok || len(cands) == 0 {
		return nil
	}
	listed := map[string]bool{}
	for _, name := range tm.Names {
		listed[name] = true
	}
	var out []startedPane
	var pids []int
	var owners map[int]tmuxdesk.PaneOwner
	ownersRead := false
	for _, c := range cands {
		if !listed[c.Name] {
			c.Read = desk.ReadPane(ctx, c.Pane)
			if !c.Read.Known {
				if !ownersRead {
					owners, _ = desk.PaneOwnerInfo(ctx)
					ownersRead = true
				}
				c.PaneGone = paneGoneFromSession(owners, c.Name, c.Pane)
			}
			if c.RanPID > 1 && c.RanStart != "" {
				pids = append(pids, c.RanPID)
			}
			out = append(out, c)
		}
	}
	if len(pids) == 0 {
		return out
	}
	starts, asked := processStarts(ps, pids)
	for i, c := range out {
		if c.RanPID > 1 && c.RanStart != "" && asked[c.RanPID] {
			same := claudecode.SameProcess(c.RanPID, c.RanStart, claudecode.FromTable(starts))
			out[i].Gone, out[i].Alive = !same, same
		}
	}
	return out
}

func paneGoneFromSession(owners map[int]tmuxdesk.PaneOwner, name, pane string) bool {
	inSession := false
	for _, o := range owners {
		if o.PaneID == pane {
			return false
		}
		if o.Session == name {
			inSession = true
		}
	}
	return inSession
}

// markShellOnly notes on the start records whether their pane holds only its
// shell (the agent quit inside a wrapper, or a pause stopped it there): such a
// record shows no row ("starting", "asks"), as a plain agent whose pane closed
// shows none, but it is kept, so a resume, :restart or R of the agent starts
// it with what it was started with (skip-permissions, project). Only the very
// record the poll read is marked (same pane, same start time): a restart that
// reused the pane wrote a new one.
func (a *agentsState) markShellOnly(checked []startedPane) {
	a.noteRan()
	for _, c := range checked {
		st, ok := a.Started[c.Name]
		if !ok || st.Pane != c.Pane || !st.At.Equal(c.At) {
			continue
		}
		if !c.Read.Known && c.PaneGone {
			st.ShellOnly, st.PaneDead, st.PaneGone, st.Ended = false, false, true, true
			st.Trust, st.Startup = false, false
			a.Started[c.Name] = st
			continue
		}
		if !c.Read.Known {
			continue
		}
		wasDead := st.PaneDead
		st.PaneGone = false
		st.ShellOnly, st.PaneDead = c.Read.OnlyShell, c.Read.Dead
		switch {
		case c.Read.Dead:
			st.Ended = true
		case c.Read.OnlyShell, c.Alive, !c.Read.Other:
			st.Ended = false
		case c.Gone:
			st.Ended = true
		case wasDead:
			st.Ended = false
		}
		if st.Ended {
			st.Trust, st.Startup = false, false
		}
		a.Started[c.Name] = st
	}
}

func (a *agentsState) noteRan() {
	for _, s := range a.Sessions {
		name := a.TmuxNames[s.ID]
		st, ok := a.Started[name]
		if !ok || name == "" || s.PID <= 1 || st.Pane == "" || a.TmuxPanes[s.ID] != st.Pane {
			continue
		}
		st.RanPID, st.RanStart, st.Ended, st.PaneDead, st.PaneGone = s.PID, a.restore.starts[s.ID], false, false, false
		a.Started[name] = st
	}
}

// startedAfter reports whether Arbor started the named session after t (a
// poll's start), so that poll's list cannot speak for it.
func (a *agentsState) startedAfter(name string, t time.Time) bool {
	st, ok := a.Started[name]
	return ok && !t.IsZero() && st.At.After(t)
}

// startedNames lists the sessions Arbor started and still remembers.
func (a *agentsState) startedNames() []string {
	var names []string
	for name := range a.Started {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// unlistedRows are rows for sessions Arbor started that Claude Code has not
// listed (yet). The row is jumpable from the tmux name alone: the agent may be
// parked on a trust or permissions prompt, and that is answered by jumping in.
// They come by project id (the project the agent was started for; one that is
// no longer a project falls under "" for Other), so an agent started into
// another project shows under that project's heading.
func (m *State) unlistedRows() map[string][]Row {
	mapped := m.codexNames() // a Codex agent has its own row
	for _, name := range m.agents.TmuxNames {
		mapped[name] = true
	}
	listedPanes := map[string]int{}
	for id, pane := range m.agents.TmuxPanes {
		if pane != "" {
			listedPanes[pane] = m.agents.PanePIDs[id]
		}
	}
	for _, p := range slices.Concat(m.agents.CodexPanes, m.agents.OpenCodePanes, m.agents.BasicPanes) {
		if p.PaneID != "" {
			listedPanes[p.PaneID] = 0
		}
	}
	rows := map[string][]Row{}
	for _, name := range m.agents.startedNames() {
		st := m.agents.Started[name]
		if pid, listed := listedPanes[st.Pane]; st.Pane != "" && listed && (pid <= 1 || st.PID <= 1 || pid == st.PID) {
			continue
		}
		if mapped[name] || st.ShellOnly || st.Ended && !st.PaneDead && !st.PaneGone || programs.ByProgram(st.Program).IsOpenCode() || programs.ByProgram(st.Program).Limited() { // ShellOnly: only its shell is left (markShellOnly)
			continue
		}
		id := st.ProjectID
		if _, known := m.agents.Projects[id]; id != m.host.Project().ID && !known {
			id = ""
		}
		late := time.Since(st.At) > unlistedAfter
		row := Row{Key: "tmux:" + name, TmuxName: name, Rank: RankWorking, StartLate: late, Since: st.At, StartProgram: st.Program}
		row.AgentRow = ui.AgentRow{Name: common.CleanLine(name, common.MaxTitleRunes), State: "starting", Age: common.ShortAge(st.At)}
		switch {
		case st.Ended:
			row.State, row.Rank, row.StartLate = EndedState, RankOther, false
		case st.Trust: // the last read of its pane showed the trust dialog
			row.State, row.Warn, row.Rank = trustRowState, true, RankNeedsYou
		case st.Startup: // ... or the Code Mode question
			row.State, row.Warn, row.Rank = startupRowState, true, RankNeedsYou
		case late:
			row.Warn, row.Rank = true, RankNeedsYou
		}
		k := programs.ByProgram(st.Program)
		if !k.Known() {
			k = programs.ByID(programs.IDClaudeCode)
		}
		m.tagSkip(&row, k, st.Pane, st.PID)
		m.decorateRow(&row)
		rows[id] = append(rows[id], row)
	}
	return rows
}

// trustWaiting is what the right pane says when the pane of a started agent
// shows the folder trust dialog; trustRowState is the short form for its row.
const (
	trustWaiting  = "waiting for you to trust the folder: A then 1 trusts it"
	trustRowState = "trust folder"
	// startupRowState is the row's word for the Code Mode question.
	startupRowState = "Code Mode?"
)

// UnlistedDetail is the right pane for such a row.
func (m *State) UnlistedDetail(row Row) ui.ClaudeDetail {
	switch k := programs.ByRuntime(row.Runtime); {
	case k.IsCodex():
		return m.CodexRowDetail(row)
	case k.IsOpenCode():
		return m.openCodeDetail(row)
	case k.Limited():
		return m.basicDetail(row)
	}
	d := ui.ClaudeDetail{Name: row.Name, Project: firstText(m.rowProjectName(row), "Other"), State: row.State}
	d.Hint = m.tmuxHint()
	if st, ok := m.agents.Started[row.TmuxName]; ok && row.State == "starting" {
		d.Reason = startedDetail(st.Skip)
	}
	switch st := m.agents.Started[row.TmuxName]; {
	case st.Ended:
		d.Reason = row.Name + " has ended"
		d.Hint = "Its pane is still open with its last screen; close it with :sweep or in tmux."
		if st.PaneGone {
			d.Hint = "Its pane is closed; only a shell you opened is left in its session. Arbor never types into it."
		}
	case st.Trust:
		d.Reason = row.Name + " is " + trustWaiting
		d.Hint = "Press A, then 1 (yes, trust this folder) or 2 (no, exit: the agent stops). Or Enter shows its pane beside Arbor to answer there. Arbor never picks for you. " + m.focusBack() + " returns to this list."
	case st.Startup:
		d.Reason = row.Name + " is waiting for you: Claude Code asks whether to turn on Code Mode"
		d.Hint = "Enter shows its pane beside Arbor. Or press A, then 1 (start without Code Mode) or 2 (turn on Code Mode). Arbor never picks for you. " + m.focusBack() + " returns to this list."
	case time.Since(st.At) > unlistedAfter:
		d.Reason = row.Name + " is still starting: it is in tmux but Claude Code hasn't listed it yet, so it may be waiting on a prompt"
	}
	m.addTitle(&d, row.TmuxName, "")
	d.ExtraFlags = m.ExtraFlagsOf(row)
	return d
}

// ---- sorting ----

// The sort positions of the states in a project's rows, top to bottom.
// agentRank is a row's sort position (rankNeedsYou comes first).
type agentRank int

const (
	RankNeedsYou agentRank = iota
	RankQuiet              // working, but the screen has not changed for a while (agents_quiet.go)
	RankWorking
	RankIdle
	RankOther // everything finished or unknown, and the worktrees
)

// stateRank orders states for the desk: who needs you first, then who has
// gone quiet (decided by the screen, see quietMark), then who is working, then
// idle, then everything finished or unknown.
func stateRank(s claudecode.State) agentRank {
	switch s {
	case claudecode.StateNeedsYou:
		return RankNeedsYou
	case claudecode.StateWorking:
		return RankWorking
	case claudecode.StateIdle:
		return RankIdle
	case claudecode.StateDone, claudecode.StateFailed, claudecode.StateStopped, claudecode.StateUnknown:
		// done, failed, stopped and unknown all rank last, below
	}
	return RankOther
}

type startPlace struct {
	node  []int
	since time.Time
	name  string
	key   string
}

func (m *State) startPlaceOf(r Row) startPlace {
	p := startPlace{since: r.Since, name: strings.ToLower(r.Name), key: r.Key}
	if id := m.rowAgent(r).node; id != "" {
		for _, part := range strings.Split(id, ".") {
			n, err := strconv.Atoi(part)
			if err != nil {
				return p
			}
			p.node = append(p.node, n)
		}
	}
	return p
}

func (a startPlace) before(b startPlace) bool {
	if (a.node == nil) != (b.node == nil) {
		return a.node != nil
	}
	if c := slices.Compare(a.node, b.node); c != 0 {
		return c < 0
	}
	if a.since.IsZero() != b.since.IsZero() {
		return !a.since.IsZero()
	}
	if !a.since.Equal(b.since) {
		return a.since.Before(b.since)
	}
	if a.name != b.name {
		return a.name < b.name
	}
	return a.key < b.key
}

// sortDesk orders one project's rows: the project's lead first, then its
// specialists, then everyone else, each group in the order its agents were
// started in.
func (m *State) sortDesk(rows []Row) {
	tier := func(r Row) int {
		switch {
		case m.IsLead(r):
			return 0
		case m.IsSpecialist(r):
			return 1
		}
		return 2
	}
	type placed struct {
		row   Row
		tier  int
		place startPlace
	}
	all := make([]placed, len(rows))
	for i, r := range rows {
		all[i] = placed{r, tier(r), m.startPlaceOf(r)}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].tier != all[j].tier {
			return all[i].tier < all[j].tier
		}
		return all[i].place.before(all[j].place)
	})
	for i := range all {
		rows[i] = all[i].row
	}
}

const underLeadIndent = "  "

func (m *State) indentUnderLead(rows []Row) []Row {
	lead := slices.IndexFunc(rows, m.IsLead)
	if lead < 0 {
		return rows
	}
	under := false
	for i := range rows {
		r := &rows[i]
		if isAgentRow(*r) && r.Indent == "" {
			under = i != lead
		}
		if under {
			r.Indent = underLeadIndent + r.Indent
		}
	}
	return rows
}

func (m *State) UnderLead(block []Row, branched map[string]string) map[string]string {
	at := slices.IndexFunc(block, m.IsLead)
	if at < 0 {
		return branched
	}
	lead := block[at].Key
	here := map[string]bool{}
	for _, r := range block {
		here[r.Key] = isAgentRow(r)
	}
	out := map[string]string{}
	for key, up := range branched {
		if key != lead && here[up] {
			out[key] = up
		}
	}
	for _, r := range block {
		if !isAgentRow(r) || r.Worker || r.Key == lead || out[r.Key] != "" {
			continue
		}
		out[r.Key] = firstText(m.workerParentKey(block, r), lead)
	}
	for _, r := range block {
		if out[r.Key] == "" {
			continue
		}
		seen := map[string]bool{}
		k := r.Key
		for k != "" && k != lead && !seen[k] {
			seen[k] = true
			k = out[k]
		}
		if k != lead {
			out[r.Key] = lead
		}
	}
	return out
}

func (m *State) workerParentKey(block []Row, r Row) string {
	parent, ok := m.workerParentOf(r)
	if !ok {
		return ""
	}
	for _, s := range block {
		if _, worker := m.workerParentOf(s); !worker && m.rowCalled(s, parent) {
			return s.Key
		}
	}
	return ""
}

// ---- showing an agent ----

// tmuxHint is the right pane's line for an agent that lives in tmux: what
// Enter does and how to get back to this list. It never asks tmux (the key is
// read once in the poll), so it is safe to call while drawing.
func (m *State) tmuxHint() string {
	back := tmuxdesk.FocusFallback
	if m.desk != nil {
		back = m.desk.FocusPhrase()
	}
	return "Enter shows it beside Arbor and moves you into it (Enter again puts it back); " + back + " returns to this list. To end it, quit it inside."
}

// ---- worker worktrees ----

const (
	// maxWorktreesPerProject caps how many worker folders are inspected for
	// one project, so a pile of old ones cannot make a poll slow.
	maxWorktreesPerProject = 12
	// maxGitFile is the biggest ".git" or HEAD file that is read.
	maxGitFile = 4096
)

// WorkerWorktree is one folder a Claude Code lead made for a worker.
type WorkerWorktree struct {
	Dir     string // the folder
	Branch  string
	Changed int
	Known   bool // false when the changes could not be listed
	skipped bool // the poll did not count the changes: nothing showed them (countedFolders)
}

// readWorktrees looks at <project>/.claude/worktrees/agent-* for each
// project (a map from project id to folder), and counts the changes of the
// folders count says something shows. It runs in the poll command.
func readWorktrees(ctx context.Context, projects map[string]string, count func(dir string) bool) map[string][]WorkerWorktree {
	out := map[string][]WorkerWorktree{}
	for id, path := range projects {
		for _, dir := range workerFolders(path) {
			w := WorkerWorktree{Dir: dir, Branch: WorktreeBranch(dir)}
			if !count(dir) {
				w.skipped = true
				out[id] = append(out[id], w)
				continue
			}
			// Changes is the hardened git of internal/claudecode.
			if changes, err := claudecode.Changes(ctx, dir, ""); err == nil {
				w.Changed, w.Known = len(changes), true
			}
			out[id] = append(out[id], w)
		}
	}
	return out
}

// workerFolders lists the agent-* folders under a project's worktrees folder.
// A symbolic link is skipped: git would run in whatever it points to.
func workerFolders(project string) []string {
	matches, err := filepath.Glob(filepath.Join(project, ".claude", "worktrees", "agent-*"))
	if err != nil {
		return nil
	}
	sort.Strings(matches)
	var dirs []string
	for _, match := range matches {
		info, err := os.Lstat(match)
		if err == nil && info.IsDir() {
			dirs = append(dirs, match)
		}
		if len(dirs) == maxWorktreesPerProject {
			break
		}
	}
	return dirs
}

// WorktreeBranch finds the branch a worktree has checked out by reading two
// small files, not by running git: the worktree's ".git" file says where its
// private git folder is, and that folder's HEAD names the branch. When
// anything is unclear the folder's name is returned instead.
func WorktreeBranch(dir string) string {
	fallback := filepath.Base(dir)
	pointer := readSmallFile(filepath.Join(dir, ".git"))
	gitdir, found := strings.CutPrefix(strings.TrimSpace(pointer), "gitdir:")
	if !found {
		return fallback
	}
	gitdir = strings.TrimSpace(gitdir)
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(dir, gitdir)
	}
	head := strings.TrimSpace(readSmallFile(filepath.Join(gitdir, "HEAD")))
	if branch, ok := strings.CutPrefix(head, "ref: refs/heads/"); ok && branch != "" {
		return common.CleanLine(branch, common.MaxTitleRunes)
	}
	return fallback
}

// readSmallFile returns a regular file's text, or "" if it is missing, not a
// regular file or bigger than maxGitFile.
func readSmallFile(path string) string {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxGitFile {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// worktreeRows are the lines under a project's group, one per leftover worker
// folder, only while :worktrees has them showing.
// The cursor can rest on one, and R reviews its branch; it has no other
// actions (the folder belongs to the lead that made it).
func (m *State) worktreeRows(projectID string) []Row {
	if !m.agents.ShowWorktrees { // hidden unless :worktrees asked for them (agents_worktrees.go)
		return nil
	}
	var rows []Row
	claimed := m.claimedWorktrees() // a folder that belongs to a listed worker is drawn under its lead instead
	for _, w := range m.agents.Worktrees[projectID] {
		if claimed[w.Dir] {
			continue
		}
		state := "changes unknown"
		if w.Known {
			state = common.Plural(w.Changed, "changed file")
		}
		row := Row{Key: "worktree:" + w.Dir, Worktree: w.Dir, Rank: RankOther}
		row.AgentRow = ui.AgentRow{Name: "worker worktree: " + w.Branch, State: state, Dim: true}
		rows = append(rows, row)
	}
	return rows
}

// worktreeDetail is the right pane for a worker worktree row.
func (m *State) worktreeDetail(row Row) ui.ClaudeDetail {
	return ui.ClaudeDetail{
		Name: row.Name, Project: firstText(m.rowProjectName(row), "Other"), State: row.State,
		Worktree: common.CleanLine(row.Worktree, 200),
		Hint:     ":review reviews this branch against main with a review identity.",
	}
}

// ---- the desk's words ----

// tmuxRefusal explains why a Claude Code tmux agent can't start now, or
// returns "".
func (m *State) tmuxRefusal() string { return m.tmuxRefusalFor(tmuxdesk.ProgramClaude) }

// tmuxRefusalFor is tmuxRefusal for the program the agent would run: tmux
// must be there, and so must claude or codex.
func (m *State) tmuxRefusalFor(program string) string {
	switch {
	case m.desk == nil || !m.desk.Available():
		return "tmux wasn't found on PATH, so an agent can't start"
	case program == tmuxdesk.ProgramCodex && !programOnPath(m.desk.CodexBin):
		return "Codex wasn't found on PATH, so a Codex agent can't start"
	case programs.ByProgram(program).IsOpenCode() && m.programMissing(program):
		return "OpenCode wasn't found on PATH, so an OpenCode agent can't start"
	case programs.ByProgram(program).Limited() && m.programMissing(program):
		return notInstalledReason(programs.ByProgram(program))
	case program != tmuxdesk.ProgramCodex && !programs.ByProgram(program).IsOpenCode() && !programs.ByProgram(program).Limited() && !programOnPath(m.desk.ClaudeBin):
		return "Claude Code wasn't found on PATH, so an agent can't start"
	case m.agents.StartingAgent:
		return agentStarting
	}
	return ""
}

// agentStarting is tmuxRefusalFor's reason while an agent is starting.
const agentStarting = "An agent is still starting"

const keyMissedNote = "The key you pressed while it started did nothing: press it again"

// ProgramMissing says why the program of kind k is not there to start an
// agent (agentops.State.ProgramMissing): tmuxRefusalFor's reason about the
// program itself. "" when it is there, or when tmux is not there either (then
// nothing starts, and RestoreRefusal says so).
func (m *State) ProgramMissing(k programs.Kind) string {
	if m.desk == nil || !m.desk.Available() {
		return ""
	}
	if why := m.tmuxRefusalFor(k.Program); why != agentStarting {
		return why
	}
	return ""
}

// programOnPath reports whether a program (claude or codex) can be found.
func programOnPath(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}

// worktreeProjects is the project id -> folder map the poll reads worker
// worktrees for: the open project and every project that has a session.
func worktreeProjects(open workspace.Project, groups map[string]SessionGroup) map[string]string {
	projects := map[string]string{}
	if open.Path != "" && !open.IsPersonal() {
		projects[open.ID] = open.Path
	}
	for _, g := range groups {
		if g.Found && g.Path != "" {
			projects[g.ProjectID] = g.Path
		}
	}
	return projects
}

// sharesTmuxSession reports whether another listed session lives in the tmux
// session called name.
func (m *State) sharesTmuxSession(id, name string) bool {
	for _, o := range m.agents.Sessions {
		if o.ID != id && m.tmuxNameOf(o.ID) == name {
			return true
		}
	}
	return false
}
