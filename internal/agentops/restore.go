package agentops

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file brings back the agents a restart stopped.
//
// The idea in plain words: when the Mac restarts or the tmux server dies,
// every agent's Claude process ends, but Arbor knows which conversation each
// one was in. So while an agent runs, Arbor keeps on its node what it would
// need to start it again (its conversation id, folder, model, skip flag). When
// Arbor next starts and finds such an agent gone without you having stopped
// it, its row turns dim, "stopped by a restart", and R (after y) or w on the
// row starts it again with claude --resume, in its own folder, under its own
// name. Nothing restarts on its own: a restore spends tokens.
//
// The same idea fixes how Arbor follows its own agents: an agent is the
// process Arbor started (tmux session, pane, pid and start time), not the
// conversation id the list keys it by, so /clear and /resume no longer turn one
// agent into two nodes.

// RestoreSpec is everything one restore needs, read from the agent's node.
type RestoreSpec struct {
	Runtime string // tree.RuntimeClaude (the only runtime that is restored)
	ID      string // the conversation to continue (claude --resume)
	Dir     string // the folder it worked in: its worktree or the project folder
	Name    string // the tmux session name it had
	Model   string // the model it was started on, "" for the default
	// Role is the identity it was started with, Effort and Permission its
	// effort and permission mode ("" for a plain start).
	Role, Effort, Permission string
	Flags                    string // the owner's extra flags for claude (tree.Node.AgentFlags)
	// OwnerName is the --name the owner gave it when Arbor did not start it
	// (tree.Node.AgentName): the start names its conversation with it rather
	// than with the tmux session's name. "" for none.
	OwnerName string
	Skip      bool // Arbor started it with the permission prompts skipped
	// OldPID and OldStart are the process Arbor recorded: the restore checks
	// again that it is gone, and never reuses a pane that still runs it.
	OldPID    int
	OldStart  string
	OldPane   string // the pane Arbor recorded (a w resume or :restart stopped it), "" when not known
	ProjectID string // the project it belongs to
}

// RestoreResult is where a restored agent now runs.
type RestoreResult struct {
	// Pane is where it runs: its tmux session (its old name, or name-2 when
	// that was taken), the pane and the pane's process, whose start and
	// server are the new process's identity (Host.Identifier).
	Pane   tracking.Pane
	Reused bool // the leftover shell session was reused (respawn-pane)
	// Fresh says it started as a new conversation: Claude Code had no
	// transcript of its old one (it was never spoken to), so there was
	// nothing to continue and nothing to lose.
	Fresh bool
}

// restoreItem is one agent to restore, with the worktree to put back first
// when it was removed.
type restoreItem struct {
	NodeID  string
	Name    string
	Spec    RestoreSpec
	Tree    string // the worktree, "" for an agent in the project folder
	Branch  string
	RepoDir string
	Round   *restoreRound // the R or w it belongs to
}

// restoreRound is one R (or w): how many of its restores are still running,
// and what became of the others. When the last one answers in a round of two
// or more, the notice sums up the whole round (how many were restored, how
// many of those started fresh, which were not and why), so the last agent's
// own "Restored ..." line does not hide the others. The engines of several projects record its answers, one at a
// time on the screen thread.
type restoreRound struct {
	left     int
	restored []string
	fresh    int      // of restored: started fresh (no conversation to continue)
	notDone  []string // "name: why", or "a, b of P: why" for several
	notDoneN int      // agents not restored: one line can name several
	// elsewhere are the agents another Arbor window restores (it held their
	// claim): not counted as this round's, named in a plain note.
	elsewhere []string
}

// roundDone counts one answer of the round; failed is "name: why" when the
// agent was not restored (or not recorded), "" when it was, and fresh says it
// started as a new conversation.
func (m *State) roundDone(it restoreItem, failed string, fresh bool) {
	r := it.Round
	if r == nil {
		return
	}
	r.left--
	if failed == "" {
		r.restored = append(r.restored, it.Name)
		if fresh {
			r.fresh++
		}
	} else {
		r.notDone = append(r.notDone, failed)
		r.notDoneN++
	}
	if r.left > 0 || len(r.restored)+r.notDoneN < 2 {
		return
	}
	m.host.SetNotice(r.summary())
}

// summary is the notice of a finished round of two or more, short enough for
// a narrow screen: "Restored 2 of 3 agents (1 started fresh). Not restored:
// name: why".
func (r *restoreRound) summary() string {
	total := len(r.restored) + r.notDoneN // a refused line can name several agents ("bob, bwt of pB: ...")
	note := "Restored " + common.Plural(len(r.restored), "agent")
	if len(r.notDone) > 0 {
		note = "Restored " + strconv.Itoa(len(r.restored)) + " of " + common.Plural(total, "agent")
	}
	if r.fresh > 0 {
		note += " (" + strconv.Itoa(r.fresh) + " started fresh: nothing to continue)"
	}
	note += "."
	if len(r.notDone) > 0 {
		note += " Not restored: " + common.CleanLine(strings.Join(r.notDone, "; "), 160)
	}
	if len(r.elsewhere) > 0 {
		note += " " + r.elsewhereNote()
	}
	return note
}

// MsgProject is the project an answer of the agentops engine belongs to, "" for
// any other message: every flow records its answer in the tree of the project
// it was started in, whichever project is open (a restore's, a fold's, a
// pause's, a delete's, each step of :restart ...), and the shell hands the
// answer to that project.
func MsgProject(msg tea.Msg) string {
	switch msg := msg.(type) {
	case restoreDoneMsg:
		return msg.Item.Spec.ProjectID
	case foldPreparedMsg:
		return msg.Project
	case foldSummaryMsg:
		return msg.Project
	case foldMergedMsg:
		return msg.Project
	case foldSentMsg:
		return msg.Project
	case foldCleanedMsg:
		return msg.Project
	case foldNoticeMsg:
		return msg.Project
	case foldPRMsg:
		return msg.Project
	case foldWatchMsg:
		return msg.Project
	case SummaryEditedMsg:
		return msg.Project
	case shipDoneMsg:
		return msg.Project
	case pauseDoneMsg:
		return msg.Project
	case resumeDoneMsg:
		return msg.Project
	case restartStepMsg:
		return msg.Project
	case restartNextMsg:
		return msg.Project
	case stopOneMsg:
		return msg.Project
	case deleteDoneMsg:
		return msg.Project
	case outsideStopMsg:
		return msg.Project
	case outsideResumeMsg:
		return msg.Project
	}
	return ""
}

// restoreDoneMsg is the answer of one restore.
type restoreDoneMsg struct {
	Item  restoreItem
	Res   RestoreResult
	Added bool // the worktree folder was put back
	Err   error
}

// ---- following an agent Arbor started ----

// startedAs notes, on a node whose agent Arbor just started again, the tmux
// session it runs in: the node is known by that name until the list shows the
// agent, and then takes the list's id (SyncClaudeNodes). Its id is that tmux
// key meanwhile, not the old list id: an agent node with no id is not written
// to the session file (a project switched before the next poll would lose it),
// and the conversation it continues may not be the one it had (a /clear Arbor
// did not see is followed), so the old id could point at the wrong listing.
// A Codex agent's id is its tmux name.
func startedAs(n *tree.Node, session string) {
	n.LiveKey = "tmux:" + session
	n.ClaudeID = "tmux:" + session
	if n.AgentRuntime == tree.RuntimeCodex {
		n.ClaudeID = session
	}
}

// noteResumed tells the Agents view that w started a paused Claude agent again
// under session (Host.NoteRestarted), as had: its record of the agents Arbor
// started this run follows the agent to the name it runs as now, so its skip
// and identity are found there on the next pause and resume. Skip is the
// node's: the record that had it went with the agent's pane when the pause
// closed it, and a record written without it would be read back into the
// node by the next poll.
func noteResumed(host Host, n *tree.Node, had, oldPane, dir string, p tracking.Pane) {
	if n.AgentRuntime == tree.RuntimeCodex {
		return // the record is for Claude agents (a Codex agent is resumed by its folder)
	}
	spec := RestoreSpec{Runtime: tree.RuntimeClaude, ID: n.ResumeID, Dir: dir, Name: had, Model: n.AgentModel,
		Skip: n.SkipPermissions, Role: n.AgentRole, Effort: n.AgentEffort, Permission: n.AgentPermission,
		Flags: n.AgentFlags, OwnerName: n.AgentName, ProjectID: host.Project().ID, OldPane: oldPane}
	host.NoteRestarted(spec, RestoreResult{Pane: p})
}

// hasProcess reports whether a node can still stand for a running agent: not
// folded, ended, paused, ended by you or stopped by a restart.
func hasProcess(n *tree.Node) bool {
	return n.Status != tree.StatusFolded && n.Status != tree.StatusKilled && !n.Paused && !n.EndedByYou && !n.StoppedByRestart
}

// recordStartedWith saves what Arbor started the agent with: skip, model and,
// for an agent in the project folder, the folder (until the poll reads it from
// the agent itself). It returns true when the node changed.
func recordStartedWith(n *tree.Node, e AgentEntry) bool {
	changed := n.SkipPermissions != e.StartedSkip || n.AgentModel != e.StartedModel
	n.SkipPermissions, n.AgentModel = e.StartedSkip, e.StartedModel
	if n.AgentRole != e.StartedRole || n.AgentEffort != e.StartedEffort || n.AgentPermission != e.StartedPermission {
		n.AgentRole, n.AgentEffort, n.AgentPermission, changed = e.StartedRole, e.StartedEffort, e.StartedPermission, true
	}
	// A record found by its marks (after Arbor was started again) knows no
	// flags: it never blanks what the node saved. Flags can't be changed on a
	// running agent, so a non-empty value is always the right one.
	if e.StartedFlags != "" && n.AgentFlags != e.StartedFlags {
		n.AgentFlags, changed = e.StartedFlags, true
	}
	if n.WorktreePath == "" && n.ClaudeCwd == "" && e.StartedDir != "" {
		n.ClaudeCwd, changed = e.StartedDir, true
	}
	return changed
}

// followOwn keeps on the node of an agent Arbor started what a restore needs:
// its conversation id, its process start time and its folder. It changes the
// node only when one of them changed (the caller then saves), and only when
// the listing is provably that agent's process. It returns true on a change.
func (m *State) followOwn(n *tree.Node, e AgentEntry, byRule bool) bool {
	if n.Type != tree.NodeAgent || n.Outside || e.Outside || e.Worker || e.PID <= 1 || n.Process.TmuxSession == "" {
		return false
	}
	changed := false
	// The start only of the process the rule bound to it, and only when claude
	// is the pane's own process.
	if byRule && n.Process.TmuxPID == e.PID && tracking.LearnStart(n, e.ProcStart) {
		changed = true
	}
	if e.SessionID != "" && n.ResumeID != e.SessionID {
		n.ResumeID, changed = e.SessionID, true
	}
	// The folder: kept for an agent in the project folder, and for a worktree
	// agent only when it moved out of its worktree (a /resume of another
	// folder's conversation moves the process there).
	cwd := e.Cwd
	if n.WorktreePath != "" && sameFolder(cwd, n.WorktreePath) {
		cwd = ""
	}
	if cwd != "" && n.ClaudeCwd != cwd || cwd == "" && n.WorktreePath != "" && n.ClaudeCwd != "" {
		n.ClaudeCwd, changed = cwd, true
	}
	return changed
}

// ---- a record left behind by a restart Arbor did not record ----

// repairStale points the record of an agent Arbor started back at the
// process it runs as now, when the recorded one is gone and the agent was
// started again without the record following it (an old :restart restarted the agents of a project that was not
// open through the path for agents Arbor did not start, which never touched
// their nodes; pause, delete, :restart and :close then refused them because
// the pane on record no longer matched).
//
// The record moves only when all of these hold: the node is an agent Arbor
// started that should be running (not paused, folded, ended or stopped by a
// restart), the last poll read its recorded process and it is gone, and the
// Agents view finds exactly one live process for it (Host.RestartedProcessOf:
// its conversation or the one it went on as by a /clear, its folder, a tmux
// pane, and a command line Arbor would have produced for it). A process that
// another node already records is never taken. Anything else leaves the record
// as it is, so the checks that refuse a mismatch stay exactly as strict. It
// returns true when a record changed (the caller saves).
func (m *State) repairStale() bool {
	changed := false
	for _, n := range m.agentNodes() {
		if n.Type != tree.NodeAgent || n.Outside || n.AgentRuntime == tree.RuntimeCodex || !hasProcess(n) ||
			n.Process.TmuxSession == "" || n.Process.TmuxPID <= 1 || n.ResumeID == "" {
			continue
		}
		if gone, known := m.host.ProcessGone(n.Process.TmuxPID, n.Process.ClaudeStart); !gone || !known {
			continue
		}
		p, ok := m.host.RestartedProcessOf(n)
		if !ok || p.PID <= 1 || p.Pane == "" || p.Session == "" || p.Start == "" || m.processClaimed(n, p.PID) {
			continue
		}
		was := fmt.Sprintf("%s %d", n.Process.TmuxPane, n.Process.TmuxPID)
		server, _ := m.host.TmuxServer()
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: server, Session: p.Session, ID: p.Pane, First: tracking.Proc{PID: p.PID, Start: p.Start}}, At: time.Now()}) // the identity too: the record binds the live process, not the dead one
		m.host.ForgetMiss(n.ID)
		m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + ": its record follows the process it runs as now (" +
			was + " ended; now " + fmt.Sprintf("%s %d", p.Pane, p.PID) + ")")
		changed = true
	}
	return changed
}

// processClaimed reports whether a node other than n records pid as its
// process (an agent Arbor started, or one it adopted).
func (m *State) processClaimed(n *tree.Node, pid int) bool {
	for _, o := range m.agentNodes() {
		if o == n || o.Status == tree.StatusFolded || o.Status == tree.StatusKilled {
			continue
		}
		if o.Process.TmuxPID == pid || o.Process.ClaudePID == pid {
			return true
		}
	}
	return false
}

// markSeen notes that this run of Arbor saw the node's agent listed, and which
// tmux server was running then (its start time). An agent seen alive that then
// disappears while that same server runs ended while Arbor watched (it is not
// a restart), so it ends as before.
//
// The server is stored only when tmux answered: a poll whose tmux call failed
// says nothing about which server ran, and storing "" would make the next real
// answer look like a new server.
func (m *State) markSeen(n *tree.Node) {
	if m.book().seenAlive == nil {
		m.book().seenAlive, m.book().seenServer = map[string]bool{}, map[string]string{}
	}
	m.book().seenAlive[n.ID] = true
	if server, known := m.host.TmuxServer(); known {
		m.book().seenServer[n.ID] = server
	}
}

// ---- what a restart left behind ----

// restartCandidate reports whether a restart could have stopped n: an agent
// Arbor started in tmux, with a conversation to resume, that should be
// running (not paused, ended, folded, or stopped by a restart already).
func restartCandidate(n *tree.Node) bool {
	switch {
	case n.Type != tree.NodeAgent || n.Outside || n.AgentRuntime == tree.RuntimeCodex:
		return false
	case n.Process.TmuxSession == "" || n.Process.TmuxPID <= 0 || n.ResumeID == "":
		return false
	case n.Paused || n.EndedByYou || n.StoppedByRestart:
		return false
	case n.Status == tree.StatusKilled || n.Status == tree.StatusFolded:
		return false
	}
	return true
}

// undecided reports whether the project may still hold an agent a restart
// stopped that Arbor has not marked yet: one that could have been stopped
// (restartCandidate) and was not seen running this run, while fewer polls
// have been judged than it takes to mark one (MissesToRemove). Right after
// Arbor is opened again every recorded agent is like that for a few seconds.
func (m *State) undecided() bool {
	if m.book().syncs >= m.host.MissesToRemove() {
		return false
	}
	for _, n := range m.host.Tree().State().Nodes {
		if restartCandidate(n) && !m.book().seenAlive[n.ID] {
			return true
		}
	}
	return false
}

// markStoppedByRestart turns the node into a "stopped by a restart" row. It
// returns true when the node changed.
func (m *State) markStoppedByRestart(n *tree.Node) bool {
	n.StoppedByRestart = true
	_ = m.host.Tree().SetClaudeState(n.ID, "", tree.StatusIdle)
	m.host.ForgetMiss(n.ID)
	m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + " was stopped by a restart; R restores it")
	return true
}

// RestoringNames is the tmux names of the agents being restored right now:
// the tmux sweep leaves those sessions alone.
func (m *State) RestoringNames() map[string]bool {
	names := map[string]bool{}
	for id := range m.book().restoring {
		if n := m.host.Tree().Get(id); n != nil && n.Process.TmuxSession != "" {
			names[n.Process.TmuxSession] = true
		}
	}
	return names
}

// RestoreNodes lists the agents of the State's project stopped by a restart
// that are not being restored right now, in a steady order.
func (m *State) RestoreNodes() []*tree.Node {
	var nodes []*tree.Node
	for _, n := range m.host.Tree().State().Nodes {
		if n.Type == tree.NodeAgent && n.StoppedByRestart && !m.book().restoring[n.ID] {
			nodes = append(nodes, n)
		}
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
	return nodes
}

// restoreRef is one agent R asks about: its project and its node there.
type restoreRef struct {
	Project string
	NodeID  string
}

// ---- R and w ----

// restoreLoadWait is the longest an R pressed right after Arbor was opened
// waits for Arbor to tell which agents a restart stopped (a var so tests can
// shorten it).
var restoreLoadWait = 20 * time.Second

// restoreEarly reports whether R comes too early to tell which agents a
// restart stopped: no list has been read yet, or a project still has an
// agent that is neither seen running nor marked (undecided).
func (m *State) restoreEarly() bool {
	if !m.host.AgentsPolled() {
		return true
	}
	for _, e := range m.host.ProjectEngines() {
		// A project another window holds is not synced by this one (its polls
		// skip it), so it would stay undecided for the whole run; R does not
		// offer its agents anyway (beginRestoreAll says why).
		if m.host.HeldWhy(e.host.Project().ID) != "" {
			continue
		}
		if e.undecided() {
			return true
		}
	}
	return false
}

// BeginRestoreAll is R: ask once whether to restore every agent stopped by a
// restart, in every project (Host.ProjectEngines). Pressed right after Arbor
// was opened again, before it can tell which agents a restart stopped, it
// says so and asks once it can (RestoreAfterLoad), rather than saying that
// none was stopped.
func (m *State) BeginRestoreAll() tea.Cmd {
	if m.restoreEarly() {
		var deadline tea.Cmd
		if m.restoreWait.IsZero() {
			m.restoreWait = time.Now().Add(restoreLoadWait)
			// The wait ends at its deadline even if no poll comes meanwhile.
			deadline = tea.Tick(restoreLoadWait+100*time.Millisecond, func(time.Time) tea.Msg { return RestoreWaitMsg{} })
		}
		if time.Now().Before(m.restoreWait) {
			m.host.SetNotice("Arbor is still reading which agents were running; R asks about them in a moment, once it knows")
			return deadline
		}
	}
	m.restoreWait = time.Time{}
	return m.beginRestoreAll()
}

// RestoreWaitMsg comes when the wait of an R that waited is over: the shell
// then calls RestoreAfterLoad, as it does after each poll.
type RestoreWaitMsg struct{}

// RestoreWaiting reports whether an R is waiting for Arbor to read the agents.
func (m *State) RestoreWaiting() bool { return !m.restoreWait.IsZero() }

// CancelRestoreWait drops an R that waits (Esc): no question comes up later.
// It reports whether one was waiting.
func (m *State) CancelRestoreWait() bool {
	was := m.RestoreWaiting()
	m.restoreWait = time.Time{}
	return was
}

// RestoreAfterLoad runs the R that waited, after a poll, once Arbor can tell
// which agents a restart stopped (or the wait is over). busy says something
// has the keyboard now (a box, a question, a panel): then it only says to
// press R again, so no question opens under the owner's hands.
func (m *State) RestoreAfterLoad(busy bool) tea.Cmd {
	if m.restoreWait.IsZero() || m.restoreEarly() && time.Now().Before(m.restoreWait) {
		return nil
	}
	m.restoreWait = time.Time{}
	if busy || m.fold != nil || m.stopNode != "" || m.RestorePending() {
		m.host.SetNotice("Arbor has read which agents were running: press R again to restore the stopped ones")
		return nil
	}
	return m.beginRestoreAll()
}

// beginRestoreAll is R once Arbor can tell which agents a restart stopped.
func (m *State) beginRestoreAll() tea.Cmd {
	var ask []restoreRef
	var skipped []string // agents of projects known to be held elsewhere: not offered
	for _, e := range m.host.ProjectEngines() {
		nodes := e.RestoreNodes()
		if len(nodes) == 0 {
			continue
		}
		if why := m.host.HeldWhy(e.host.Project().ID); why != "" {
			var names []string
			for _, n := range nodes {
				names = append(names, common.CleanLine(agentName(n), 30))
			}
			skipped = append(skipped, strings.Join(names, ", ")+" ("+why+")")
			continue
		}
		for _, n := range nodes {
			ask = append(ask, restoreRef{e.host.Project().ID, n.ID})
		}
	}
	switch {
	case len(ask) == 0 && len(skipped) > 0:
		m.host.SetNotice("No agent can be restored now: " + common.CleanLine(strings.Join(skipped, "; "), 300))
		return nil
	case len(ask) == 0:
		m.host.SetNotice("No agent was stopped by a restart")
		return nil
	}
	if why := m.host.RestoreRefusal(); why != "" {
		m.host.SetNotice(why)
		return nil
	}
	m.restoreAsk, m.restoreSkipped = ask, strings.Join(skipped, "; ")
	return nil
}

// engineOf is the agentops engine of a project, nil when Arbor holds no tree of it.
func (m *State) engineOf(project string) *State {
	for _, e := range m.host.ProjectEngines() {
		if e.host.Project().ID == project {
			return e
		}
	}
	return nil
}

// RestorePending reports whether the "Restore N agents? y/n" question is open.
func (m *State) RestorePending() bool { return len(m.restoreAsk) > 0 }

// RestorePrompt is the question for the bottom line.
func (m *State) RestorePrompt() string {
	var names []string
	for _, r := range m.restoreAsk {
		if e := m.engineOf(r.Project); e != nil {
			if n := e.host.Tree().Get(r.NodeID); n != nil {
				names = append(names, common.CleanLine(agentName(n), 30))
			}
		}
	}
	skipped := ""
	if m.restoreSkipped != "" {
		skipped = "; not offered: " + common.CleanLine(m.restoreSkipped, 160)
	}
	return "Restore " + common.Plural(len(m.restoreAsk), "agent") + "? y/n (" + strings.Join(names, ", ") +
		"; each continues its own conversation" + skipped + ")"
}

// RestoreKey answers the question: only y restores, any other key means not
// now (the rows stay, and w restores one). Each project's agents are restored
// in that project's folder under its record: its restores are started with
// its lock held and its tree read again (Host.InProject), one project at a
// time, and they all run one after another.
func (m *State) RestoreKey(msg tea.KeyMsg) tea.Cmd {
	asked := m.restoreAsk
	m.restoreAsk = nil
	if msg.String() != "y" {
		m.host.SetNotice("Not restored. w on a stopped agent restores just that one")
		return nil
	}
	var projects []string
	byProject := map[string][]string{}
	for _, r := range asked {
		if byProject[r.Project] == nil {
			projects = append(projects, r.Project)
		}
		byProject[r.Project] = append(byProject[r.Project], r.NodeID)
	}
	var cmds []tea.Cmd
	var refused []string
	refusedN := 0 // agents the refused lines are about (one line can name several)
	still := 0
	round := &restoreRound{}
	for _, p := range projects {
		ids := byProject[p]
		e := m.engineOf(p)
		if e == nil {
			refused = append(refused, common.Plural(len(ids), "agent")+" of a project Arbor no longer lists")
			refusedN += len(ids)
			continue
		}
		why := m.host.InProject(p, func() {
			// The tree was read again just now (another Arbor window may have
			// restored or removed some of them since the question).
			var nodes []*tree.Node
			for _, id := range ids {
				if n := e.host.Tree().Get(id); n != nil && n.StoppedByRestart && !e.book().restoring[id] {
					nodes = append(nodes, n)
				}
			}
			still += len(nodes)
			c, r := e.startRestores(nodes, round)
			cmds, refused = append(cmds, c...), append(refused, r...)
			refusedN += len(r)
		})
		if why != "" {
			var names []string
			for _, id := range ids {
				if n := e.host.Tree().Get(id); n != nil {
					names = append(names, common.CleanLine(agentName(n), 30))
				}
			}
			refused = append(refused, strings.Join(names, ", ")+" of "+e.host.Project().Name+": "+why)
			refusedN += max(len(names), 1)
		}
	}
	if still == 0 && len(refused) == 0 {
		m.host.SetNotice("Nothing restored: " + common.Plural(len(asked), "agent") + " asked about " +
			"no longer stopped by a restart (restored or removed meanwhile, maybe in another Arbor window)")
		return nil
	}
	return m.restoreNotice(cmds, refused, refusedN, round)
}

// restoreOne is w on an agent stopped by a restart: restore just it.
func (m *State) restoreOne(n *tree.Node) tea.Cmd {
	if m.book().restoring[n.ID] {
		m.host.SetNotice(agentName(n) + " is being restored")
		return nil
	}
	if why := m.host.RestoreRefusal(); why != "" {
		m.host.SetNotice(why)
		return nil
	}
	round := &restoreRound{}
	cmds, refused := m.startRestores([]*tree.Node{n}, round)
	return m.restoreNotice(cmds, refused, len(refused), round)
}

// restoreItemFor works out one restore, or says why the agent can't be
// restored.
func (m *State) restoreItemFor(n *tree.Node) (restoreItem, string) {
	name := agentName(n)
	dir := firstNonEmpty(n.ClaudeCwd, n.WorktreePath)
	switch {
	case n.ResumeID == "":
		return restoreItem{}, name + ": Arbor has no conversation id for it"
	case dir == "":
		return restoreItem{}, name + ": Arbor doesn't know which folder it worked in"
	case n.Process.TmuxSession == "":
		return restoreItem{}, name + ": Arbor has no tmux session name for it"
	}
	it := restoreItem{NodeID: n.ID, Name: name, Spec: RestoreSpec{
		Runtime: tree.RuntimeClaude, ID: n.ResumeID, Dir: dir, Name: n.Process.TmuxSession,
		Model: n.AgentModel, Skip: n.SkipPermissions,
		Role: n.AgentRole, Effort: n.AgentEffort, Permission: n.AgentPermission, Flags: n.AgentFlags, OwnerName: n.AgentName,
		OldPID: n.Process.TmuxPID, OldStart: n.Process.ClaudeStart, ProjectID: m.host.Project().ID,
	}}
	if n.WorktreePath != "" && sameFolder(dir, n.WorktreePath) {
		plan, why := m.planOwn(n, false) // its own worktree: put back first if it was removed
		if why != "" {
			return restoreItem{}, name + ": " + why
		}
		it.Tree, it.Branch, it.RepoDir = plan.Worktree, plan.Branch, plan.RepoDir
	}
	return it, ""
}

// startRestores starts the restores of the State's project's nodes: for each
// one its restore, or why it can't be restored. It runs under the project's
// lock, after the tree was read again.
func (m *State) startRestores(nodes []*tree.Node, round *restoreRound) (cmds []tea.Cmd, refused []string) {
	b := m.book()
	for _, n := range nodes {
		it, why := m.restoreItemFor(n)
		if why != "" {
			refused = append(refused, why)
			continue
		}
		// The claim on its conversation, taken here, under the project's lock,
		// after the tree was read again: another window that restores the
		// same agent holds it, and this one starts nothing for it.
		release, err := m.host.ClaimRestore(it.Spec.ID)
		if errors.Is(err, ErrRestoringElsewhere) {
			round.elsewhere = append(round.elsewhere, it.Name) // not a failure: the other window does it
			continue
		}
		if err != nil {
			refused = append(refused, it.Name+": "+err.Error())
			continue
		}
		if b.restoring == nil {
			b.restoring = map[string]bool{}
		}
		if b.restoreClaims == nil {
			b.restoreClaims = map[string]func(){}
		}
		b.restoring[n.ID] = true
		b.restoreClaims[it.Spec.ID] = release
		it.Round = round
		round.left++
		cmds = append(cmds, m.restoreCmd(it))
	}
	return cmds, refused
}

// ErrRestoringElsewhere is ClaimRestore's answer when another Arbor window
// holds the restore of that conversation: it restores the agent, and this
// window says so as a plain note, not as a failure.
var ErrRestoringElsewhere = errors.New("it is being restored in another Arbor window")

// elsewhereNote names every agent another window restores in this round.
func (r *restoreRound) elsewhereNote() string {
	return "Restored in the other Arbor window: " + common.CleanLine(strings.Join(r.elsewhere, ", "), 300)
}

// restoreNotice says what was started and what was not, and runs the
// restores one after another (tea.Sequence runs each command only after the
// one before has answered), so two tmux starts never race and each node is
// updated as soon as its agent runs.
func (m *State) restoreNotice(cmds []tea.Cmd, refused []string, refusedN int, round *restoreRound) tea.Cmd {
	round.notDone = append(round.notDone, refused...)
	round.notDoneN += refusedN
	if len(round.elsewhere) > 0 && len(refused) == 0 && len(cmds) == 0 {
		m.host.SetNotice(round.elsewhereNote())
		return nil
	}
	note := ""
	switch {
	case len(refused) > 0 && len(cmds) > 0:
		note = "Restoring " + common.Plural(len(cmds), "agent") + "... Not restored: " + common.CleanLine(strings.Join(refused, "; "), 400)
	case len(refused) > 0:
		note = "Not restored: " + common.CleanLine(strings.Join(refused, "; "), 400)
	case len(cmds) > 0:
		note = "Restoring " + common.Plural(len(cmds), "agent") + "..."
	}
	if note != "" && len(round.elsewhere) > 0 {
		note += " " + round.elsewhereNote()
	}
	if note != "" {
		m.host.SetNotice(note)
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Sequence(cmds...)
}

// restoreCmd is the command of one restore: put the worktree back when it was
// removed, then start the agent (Host.RestoreAgent).
func (m *State) restoreCmd(it restoreItem) tea.Cmd {
	var g foldGit
	var gitErr error
	if it.Tree != "" {
		g, gitErr = m.foldGit()
	}
	host, identify := m.host, m.host.Identifier()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*foldTimeout)
		defer cancel()
		out := restoreDoneMsg{Item: it}
		if it.Tree != "" {
			if gitErr != nil {
				out.Err = gitErr
				return out
			}
			out.Added, out.Err = putBackWorktree(ctx, g, it.RepoDir, it.Tree, it.Branch)
			if out.Err != nil {
				return out
			}
		}
		out.Res, out.Err = host.RestoreAgent(ctx, it.Spec)
		if out.Err == nil && out.Res.Pane.First.PID > 1 {
			out.Res.Pane.First.Start, out.Res.Pane.Server = identify(ctx, out.Res.Pane.First.PID)
		}
		return out
	}
}

// putBackWorktree puts a removed worktree folder back at the same path, from
// its branch (the same path keeps Claude Code's lookup of the conversation
// working), and checks it is on that branch. added says it was put back.
func putBackWorktree(ctx context.Context, g foldGit, repoDir, worktree, branch string) (added bool, err error) {
	if !pathExists(worktree) {
		if err := g.AddWorktree(ctx, repoDir, worktree, branch); err != nil {
			if strings.Contains(err.Error(), "already registered") || strings.Contains(err.Error(), "already checked out") {
				// git still remembers the removed folder. Arbor never prunes.
				return false, errors.New("git still has the removed worktree folder on record, so it can't be put back. Run \"git worktree prune\" in the project folder " + repoDir + ", then press w again")
			}
			return false, fmt.Errorf("could not put the worktree folder back: %w", err)
		}
		added = true
	}
	if on, err := claudecode.CurrentBranch(ctx, worktree); err != nil || on != branch {
		return added, errors.New("the worktree is not on " + branch)
	}
	return added, nil
}

// restoredNode is the node a finished restore is for, or nil when no node is
// that agent any more. It is the agent the restore was started for when it is
// still an agent link stopped by a restart with the same conversation
// (ResumeID), the same tmux session name and the same recorded process id as
// when the restore began: an id alone is a position and comes back for
// another agent after a delete. The node at the item's id is tried first,
// then every node (a reload may have moved it).
func (m *State) restoredNode(it restoreItem) *tree.Node {
	same := func(n *tree.Node) bool {
		return n != nil && n.Type == tree.NodeAgent && n.StoppedByRestart && n.ResumeID == it.Spec.ID &&
			n.Process.TmuxSession == it.Spec.Name && n.Process.TmuxPID == it.Spec.OldPID
	}
	t := m.host.Tree()
	if n := t.Get(it.NodeID); same(n) {
		return n
	}
	var found []*tree.Node
	for _, n := range t.State().Nodes {
		if same(n) {
			found = append(found, n)
		}
	}
	if len(found) != 1 {
		return nil // none, or two that can't be told apart: record nothing
	}
	return found[0]
}

// setAsideEmpty sets aside the conversation id of an agent that was just
// started fresh because that conversation had no transcript, as :close does:
// the new one's id comes with the next poll. Until then a restart or pause
// finds no id to continue, rather than starting fresh again and leaving the
// new conversation behind.
func setAsideEmpty(n *tree.Node) {
	if n.ResumeID != "" && !slices.Contains(n.PrevResumeIDs, n.ResumeID) {
		n.PrevResumeIDs = append(n.PrevResumeIDs, n.ResumeID)
	}
	n.ResumeID = ""
}

// handleRestoreDone records where the restored agent runs now (its new pane
// and process, so it is known as Arbor's own again), or says why it was not
// restored (its row stays).
func (m *State) handleRestoreDone(msg restoreDoneMsg) {
	it := msg.Item
	delete(m.book().restoring, it.NodeID)
	if release := m.book().restoreClaims[it.Spec.ID]; release != nil {
		// Given back as this message ends: it is handled under the project's
		// lock, so another window sees the record written here before it can
		// take the claim.
		delete(m.book().restoreClaims, it.Spec.ID)
		defer release()
	}
	failed := ""
	defer func() { m.roundDone(it, failed, msg.Res.Fresh) }() // after the notice of this one
	back := ""
	if msg.Added {
		back = " The worktree folder was put back at " + it.Tree + "."
	}
	if msg.Err != nil {
		failed = it.Name + ": " + common.CleanLine(msg.Err.Error(), 120)
		m.host.SetNotice("Not restored " + it.Name + ": " + common.CleanLine(msg.Err.Error(), 300) + "." + back + " It stays stopped; w tries again")
		m.host.LogEvent("Agent " + common.Quoted(it.Name) + ": restore failed (" + common.CleanLine(msg.Err.Error(), 100) + ")")
		return
	}
	t := m.host.Tree()
	n := m.restoredNode(it)
	if n == nil {
		// The node is gone, or its id names another agent now (another Arbor
		// window removed it, or deleted it and started a new one). Nothing is
		// written onto another agent's record.
		failed = it.Name + ": restored, but its record changed meanwhile, so Arbor recorded nothing"
		m.host.LogEvent("Agent " + common.Quoted(it.Name) + " restored (" + msg.Res.Pane.Session + "), but its record changed meanwhile, so nothing was recorded")
		m.host.SetNotice("Restored " + it.Name + " in tmux session " + msg.Res.Pane.Session + ", but its record was changed or removed meanwhile (maybe in another Arbor window), so Arbor recorded nothing. The agent runs on there; the list shows it as an agent Arbor did not start." + back)
		return
	}
	n.StoppedByRestart = false
	if msg.Res.Fresh {
		setAsideEmpty(n)
	}
	tracking.WriteProcess(n, tracking.Written{Pane: msg.Res.Pane, At: time.Now()})
	// Like a fresh start, the node is known by its tmux name until the list
	// shows it.
	startedAs(n, msg.Res.Pane.Session)
	_ = t.SetClaudeState(n.ID, "", tree.StatusIdle)
	m.host.NoteRestarted(it.Spec, msg.Res)
	m.host.Persist()
	how := "in a new tmux session"
	if msg.Res.Reused {
		how = "in its leftover shell session"
	}
	if msg.Res.Fresh {
		m.host.LogEvent("Agent " + common.Quoted(it.Name) + " started fresh " + how + " (" + msg.Res.Pane.Session + ") in " + it.Spec.Dir + ": it had no conversation to continue")
	} else {
		m.host.LogEvent("Agent " + common.Quoted(it.Name) + " restored " + how + " (" + msg.Res.Pane.Session + ") in " + it.Spec.Dir)
	}
	note := "Restored " + it.Name + ", continuing its own conversation"
	if msg.Res.Fresh {
		note = "Restored " + it.Name + ", started fresh: it had no conversation to continue"
	}
	if msg.Res.Pane.Session != it.Spec.Name && msg.Res.Pane.Session != tmuxdesk.PlainName(it.Spec.Name) {
		note += ". It runs as " + msg.Res.Pane.Session + ": the session " + it.Spec.Name + " exists and isn't provably the empty shell a restart leaves, so Arbor left it alone"
	}
	m.host.SetNotice(note + "." + back)
}
