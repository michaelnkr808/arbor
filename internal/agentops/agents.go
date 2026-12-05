package agentops

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is the project's agents as nodes in the tree.
//
// The idea in plain words: the tree is one picture of a project. It shows
// every Claude Code and Codex agent working in that project, a lead's workers
// under the lead, and a review under the worker whose branch it looks at. An agent node is a live mirror: what it says about the agent
// (working, needs you, idle) is copied from the Agents view's poll, never
// made up here and never saved. Only the link is saved (session id, name,
// runtime, worktree), so the node finds its agent again after a restart.
//
// What an agent is doing, whether Arbor may type into it and every safety
// check stay in the Agents view. This file only decides which nodes exist and
// which keys go where; the answering, jumping and stopping are asked of the
// Agents view through the Host.

// ---- finding nodes ----

// agentKey is the Agents view's row key for an agent node, "" when it has
// none. Mirrors carry it in memory; a link loaded from the session file gets
// it from its runtime and id.
func agentKey(n *tree.Node) string {
	switch {
	case n.LiveKey != "":
		return n.LiveKey
	case n.Type != tree.NodeAgent || n.ClaudeID == "":
		return ""
	case n.AgentRuntime == tree.RuntimeCodex:
		return "codex:" + n.ClaudeID
	case strings.HasPrefix(n.ClaudeID, "tmux:"):
		// Started and saved before the list showed it (agentsview
		// addWorktreeNode): known by its tmux name, as in the run that started it.
		return n.ClaudeID
	}
	return "claude:" + n.ClaudeID
}

// NodeAgentKey is the Agents view's row key of an agent node, "" for any other
// node. The Tree uses it to look up the node's agent letter.
func NodeAgentKey(n *tree.Node) string {
	if n == nil || !n.Type.IsAgent() {
		return ""
	}
	return agentKey(n)
}

// depth is how many parents a node has.
func (m *State) depth(n *tree.Node) int {
	d := 0
	for p := m.host.Tree().Get(n.ParentID); p != nil; p = m.host.Tree().Get(p.ParentID) {
		d++
	}
	return d
}

// NonLiveFrom is the node itself, or its nearest ancestor that is saved: a crew
// worker or a review is never saved, so something that must be kept (a new
// session's link) goes under what holds it. A missing node gives the root.
func (m *State) NonLiveFrom(id string) string {
	t := m.host.Tree()
	for n := t.Get(id); n != nil; n = t.Get(n.ParentID) {
		if !n.Type.IsLive() {
			return n.ID
		}
	}
	return tree.RootID
}

// agentNodes lists every agent node of the engine's tree (links, workers and
// reviews), deepest first and by ID within a depth, so a node is always dealt
// with before its parent.
func (m *State) agentNodes() []*tree.Node {
	var nodes []*tree.Node
	for _, n := range m.host.Tree().State().Nodes {
		if n.Type.IsAgent() {
			nodes = append(nodes, n)
		}
	}
	sort.Slice(nodes, func(i, j int) bool {
		di, dj := m.depth(nodes[i]), m.depth(nodes[j])
		if di != dj {
			return di > dj
		}
		return nodes[i].ID < nodes[j].ID
	})
	return nodes
}

// ClaudeNodes lists the links to Claude Code sessions of the engine's tree, in a
// steady order.
func (m *State) ClaudeNodes() []*tree.Node {
	var nodes []*tree.Node
	for _, n := range m.host.Tree().State().Nodes {
		if n.Type == tree.NodeAgent && n.AgentRuntime != tree.RuntimeCodex && n.ClaudeID != "" {
			nodes = append(nodes, n)
		}
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
	return nodes
}

// ClaudeNodeFor returns the record of this project the listed Claude Code
// session id is bound to by the one tracking rule (internal/tracking), or
// nil: never the record of another process (a claude --resume of its
// conversation elsewhere can hold the same id).
func (m *State) ClaudeNodeFor(id string) *tree.Node { return m.host.TrackedNode(id) }

// ---- keeping the nodes in step with the agents ----

// agentStatus is the tree status that goes with an agent's state. Only a link
// ever shows as Waiting: a worker "needing you" is shown by its mark alone, so
// Arbor's own y/n lists never pick it up.
func agentStatus(n *tree.Node, state string) tree.NodeStatus {
	status := claudeStatus(claudecode.State(state))
	if status == tree.StatusWaiting && n.Type != tree.NodeAgent {
		return tree.StatusIdle
	}
	return status
}

// SyncClaudeNodes brings the agent nodes in line with the list a successful
// poll returned. Which node follows which listing, which listings need a
// node of their own, and what becomes of a node no listing is bound to are
// decided by the one tracking rule (tracking.Reconcile, over the Index of
// every project's records and listings: docs/reference/agent-tracking.md); this
// applies its answers to the tree: a new node, a node moved onto the key its
// agent lists under now, the state the poll saw, and the end of a node whose
// agent is gone. Misses are counted by node. polledAt is when the poll began.
func (m *State) SyncClaudeNodes(polledAt time.Time) {
	if !m.host.AgentsPolled() {
		return // no list has worked yet, so there is nothing to judge by
	}
	defer func() { m.book().syncs++ }() // one more poll judged (restore.go restoreEarly)
	t := m.host.Tree()
	structural, changed := false, false // structural: the shape of the tree changed, so save it
	// A record a restart left pointing at a process that is gone follows the
	// one live process the agent provably runs as now (restore.go), before
	// the rule binds the list to the records. Saved at once, so the Index
	// reads it.
	if m.repairStale() {
		structural = true
		m.host.Persist()
	}

	project := m.host.Project().ID
	var records []tracking.SyncRecord
	for _, n := range m.agentNodes() {
		if n.Type == tree.NodeReview || n.Status == tree.StatusFolded {
			continue // a review is placed by syncReview; a folded branch is only a record now
		}
		if key := agentKey(n); key != "" {
			n.LiveKey = key
		}
		records = append(records, m.syncRecord(project, n, polledAt))
	}
	entries := m.host.ProjectAgents()
	var listings []tracking.SyncListing
	for _, e := range entries {
		l := tracking.SyncListing{Key: e.Key, ListID: e.ID, ByKey: e.Worker || e.Runtime == tree.RuntimeCodex || e.ID == ""}
		if !l.ByKey && e.TmuxName != "" {
			l.TmuxKey, l.NoProc = "tmux:"+e.TmuxName, e.PID <= 1
		}
		listings = append(listings, l)
	}
	ix := m.host.TrackIndex()
	m.forgetReplaced(ix)
	plan := tracking.Reconcile(ix, project, records, listings, m.host.MissesToRemove(), m.host.AddMiss)

	byKey := map[string]*tree.Node{} // the node each listing went to this poll (a worker's lead is found here)
	followed := map[string]bool{}
	for _, e := range entries {
		var node *tree.Node
		match := plan.Listings[e.Key]
		byRule := match.ByRule
		switch match.Step {
		case tracking.Skip:
			continue // its record is in another project, in a conflict, or a process Arbor just replaced
		case tracking.Follow:
			if node = t.Get(match.Node); node == nil {
				continue
			}
			structural = m.followKey(node, e) || structural
			structural = m.learn(ix, project, node) || structural
		case tracking.Make:
			if !e.Outside && !e.Worker && m.host.WaitsToBeRecorded(e.TmuxName) {
				continue // its whole record waits for its project's lock (agentsview recordWorktreeStart)
			}
			// The same conversation, but another process (the owner quit
			// Claude and ran claude --continue in the pane, or Arbor's marks
			// prove the new one its own): the adopted node of the old process
			// ends now, keeping nothing that could be taken for the live session.
			structural = m.endReplacedOutside(e, followed) || structural
			if e.Outside && e.ProcStart == "" {
				if e.ProcStart = ix.Proc(e.ID).Start; e.ProcStart == "" {
					continue // no start time to know its process by: Arbor can't tell which process it is yet
				}
			}
			if node = m.endedRecordOf(e); node == nil {
				if node = m.addAgentNode(e, byKey); node == nil {
					continue
				}
			}
			structural = true
		}
		byKey[e.Key], followed[node.ID] = node, true
		if node.Type == tree.NodeAgent && node.Status == tree.StatusKilled {
			if t.ReviveAgent(node.ID) == nil { // an ended link whose agent is back
				structural = true
			}
		}
		// The Agents view sets StartedHere only for the very process its start
		// journal names (its pane and process: tracking.OriginOf row 3), or
		// whose marks prove Arbor started it (row 4).
		started := e.StartedHere
		if !e.Outside && started {
			// An agent Arbor started that its record holds as one it did not
			// start (an earlier run, or another window, had no memory of
			// starting it): the very process proves it Arbor's own now.
			structural = m.claimOutside(node, e) || structural
		}
		if e.Outside {
			structural = m.followOutside(node, e) || structural
		}
		if started && !node.Outside && node.Process.TmuxSession == "" && node.Type == tree.NodeAgent && !ix.Held(e.ID, project, node.ID) {
			// An agent Arbor started: its record is kept (a saved link), so after a
			// restart it is still Arbor's own and never becomes "outside". A
			// process another record holds (a paused one, say) gets no second
			// record (tracking Index.Held).
			start, server := e.StartedStart, e.StartedServer
			if start == "" && e.PID == e.StartedPID {
				start = e.ProcStart // Arbor's start: claude is the pane's own process
			}
			if server == "" {
				server, _ = m.host.TmuxServer()
			}
			tracking.WriteProcess(node, tracking.Written{Pane: tracking.Pane{Server: server, Session: e.TmuxName, ID: e.StartedPane, First: tracking.Proc{PID: e.StartedPID, Start: start}}, At: time.Now()}) // a new process
			node.Kept = true
			structural = true
		}
		if started && !node.Outside && node.Type == tree.NodeAgent && node.Process.TmuxSession == e.TmuxName && node.Process.TmuxPID == e.StartedPID {
			// What it was started with (skip, model, folder), for a restore. A
			// worktree agent's node has its tmux record from the start already.
			structural = recordStartedWith(node, e) || structural // restore.go
		}
		m.host.ForgetMiss(node.ID)
		delete(m.book().legacyWaits, node.ID)
		m.markSeen(node)
		if node.Paused {
			continue // a paused agent is stopped on purpose; whatever the list says of it, it stays "paused"
		}
		structural = m.followOwn(node, e, byRule) || structural // what a restore needs, saved when it changes (restore.go)
		// An agent Arbor started (it recorded the tmux session) is named by that
		// session. While the poll can't tie the listing to the session, the
		// listing's own generated name must not replace the title: a resumed
		// agent would look like a different agent.
		keepsTitle := node.Process.TmuxSession != "" && e.TmuxName == "" && node.Title != ""
		if !node.Kept && !keepsTitle && node.Title != e.Name { // a found agent takes its name from the poll
			node.Title = e.Name
			if node.Type == tree.NodeAgent {
				node.ClaudeName = e.Name
			}
		}
		changed = m.followAgent(node, e.State) || changed
	}

	structural = m.syncReview(entries) || structural

	for _, n := range m.agentNodes() { // deepest first
		if n.Type == tree.NodeReview || n.Status == tree.StatusFolded || followed[n.ID] {
			continue
		}
		if n.Status == tree.StatusKilled {
			// Ended already (its session was removed from the Agents view). A
			// plain mirror has nothing to keep it; a kept link stays until deleted.
			if !n.Kept && len(n.ChildrenIDs) == 0 {
				structural = m.removeMirror(n) || structural
			}
			continue
		}
		if plan.Drop[n.ID] { // it lost a conflict over one process to another record (tracking.ResolveConflict)
			m.host.ForgetMiss(n.ID)
			if n.Outside {
				m.endOutside(n) // no resume id kept: its process is live under the other node
				structural = true
			} else {
				structural = m.dropAgentNode(n) || structural
			}
			continue
		}
		switch plan.Fates[n.ID] {
		case tracking.Running: // bound to a listing not on this project's list: it still runs
			m.host.ForgetMiss(n.ID)
			if sg, ok := ix.Sighting(project, n.ID); ok {
				if s := m.host.SessionByID(sg.ListID); s != nil {
					changed = m.followAgent(n, string(s.State)) || changed
				}
			}
		case tracking.StoppedByRestart: // kept for R, not ended
			structural = m.markStoppedByRestart(n) || structural
		case tracking.Ended:
			m.host.ForgetMiss(n.ID)
			structural = m.endRecord(n, entries) || structural
		case tracking.Unchanged, tracking.Wait, tracking.Missing:
		}
	}
	if structural {
		m.host.Persist()
	}
	if structural || changed {
	}
}

// endedRecordOf is the ended record an agent Arbor started comes back to
// when it runs again (case "busy agent not recognised" in agent-tracking.md: its tmux session was killed, and a
// script started it again with Arbor's own flags, which its marks prove): the
// one kept record of this project that ended in the conversation the listing
// continues, under the same tmux name. It comes back with its worktree,
// branch and launch facts instead of a second record beside it; its old
// process is forgotten (the start record is written from the listing next).
// nil when the listing is not Arbor's or no such record, or more than one,
// is there.
func (m *State) endedRecordOf(e AgentEntry) *tree.Node {
	if e.Outside || e.Worker || !e.StartedHere || e.SessionID == "" || e.TmuxName == "" {
		return nil
	}
	var hit *tree.Node
	for _, n := range m.agentNodes() {
		if n.Type != tree.NodeAgent || n.Status != tree.StatusKilled || n.Outside || n.Paused || n.StoppedByRestart || n.EndedByYou ||
			!n.Kept || n.AgentRuntime == tree.RuntimeCodex || n.ResumeID != e.SessionID || n.Process.TmuxSession != e.TmuxName {
			continue
		}
		if hit != nil {
			return nil // two of them: Arbor can't tell which
		}
		hit = n
	}
	// Its name must be free: no other record of any project holds or keeps
	// it (case "name kept by a restart row" in agent-tracking.md). Otherwise it stays ended, and the listing
	// gets a record of its own.
	if hit == nil || !m.host.NameFree(e.TmuxName, m.host.Project().ID, hit.ID) || m.host.Tree().ReviveAgent(hit.ID) != nil {
		return nil
	}
	tracking.ClearProcess(hit)
	hit.ClaudeID, hit.LiveKey = e.ID, e.Key
	m.host.LogEvent("Agent " + common.Quoted(agentName(hit)) + " runs again (started again outside Arbor with its own launch): its record follows it")
	return hit
}

// legacyWaitPolls is how many polls in a row a record of an earlier build
// waits on a live pid no listing is bound to (a var so tests can shorten it).
var legacyWaitPolls = 20

// syncRecord is what the poll's sync reads about one node (tracking.Reconcile):
// its facts for the rule, and for the fate table what ps says of the process it
// records and what this run saw of it.
func (m *State) syncRecord(project string, n *tree.Node, polledAt time.Time) tracking.SyncRecord {
	r := tracking.SyncRecord{Key: n.LiveKey, ProcKnown: true, HereOnly: n.Outside,
		// An agent the owner ended or deleted never comes back by its key.
		Ended: n.Status == tree.StatusKilled && !n.Paused && !n.StoppedByRestart && !n.EndedByYou}
	if n.Type == tree.NodeAgent && n.AgentRuntime != tree.RuntimeCodex {
		r.Facts = tracking.FactsOf(project, n, false)
	} else {
		// A Codex agent or a crew worker: no process the rule binds; it follows
		// the row of its key.
		r.ByKey = true
		r.Facts = tracking.RecordFacts{Project: project, Node: n.ID, ListID: n.ClaudeID, Live: !n.Paused && !n.StoppedByRestart &&
			!n.EndedByYou && n.Status != tree.StatusKilled && n.Status != tree.StatusFolded}
	}
	if n.Type == tree.NodeAgent && !n.Outside && n.AgentRuntime != tree.RuntimeCodex && n.Process.TmuxSession != "" && n.Process.TmuxPID > 1 {
		// An agent Arbor started: ps says whether the process it records still
		// runs. With no start time known (a record of an earlier build) a live
		// pid proves nothing either way: it is not taken for the agent.
		pid, start := n.Process.TmuxPID, n.Process.ClaudeStart
		if n.Process.AgentPID > 1 {
			pid, start = n.Process.AgentPID, n.Process.AgentStart
		}
		gone, known := m.host.ProcessGone(pid, start)
		// A live pid with no start time to compare (a record of an earlier
		// build) can't be told from a reused one: the record waits, but not
		// for ever. Its agent, if it ran, would be listed and bound by its
		// pid, pane and session (rule row 6a) within a poll or two; after
		// legacyWaitPolls polls with no such listing the pid is another
		// process's (a reboot reused it), and the record is taken as gone, so
		// R can offer it.
		if known && !gone && start == "" {
			b := m.book()
			if b.legacyWaits == nil {
				b.legacyWaits = map[string]int{}
			}
			if b.legacyWaits[n.ID]++; b.legacyWaits[n.ID] > legacyWaitPolls {
				gone = true
			}
		}
		r.ProcKnown = known && (gone || start != "")
		r.ProcAlive = known && !gone && start != ""
		r.Gone = known && gone
		r.CanResume = restartCandidate(n) && r.Gone
	}
	// A process written after the poll began (a start, R, :restart, :close
	// meanwhile) is one the poll could not have listed: the poll says
	// nothing about it.
	r.WrittenAfterPoll = n.Process.ProcAt > 0 && !polledAt.IsZero() && time.UnixMilli(n.Process.ProcAt).After(polledAt)
	r.SeenAlive = m.book().seenAlive[n.ID]
	seen, have := m.book().seenServer[n.ID]
	now, known := m.host.TmuxServer()
	// The same server, or no way to tell: an agent seen alive that is gone
	// ended while Arbor watched.
	r.ServerSame = !have || !known || now == seen
	return r
}

// learn writes onto a record the claude process the rule bound it to by its
// pane or by the facts of an earlier build (tracking.Index.Learned): from
// then on only that process binds it, wherever it goes and whatever
// conversation it is in. It returns true when the record changed.
func (m *State) learn(ix *tracking.Index, project string, n *tree.Node) bool {
	p, ok := ix.Learned(project, n.ID)
	if !ok || n.Outside || n.Type != tree.NodeAgent || n.Process.AgentPID == p.PID && n.Process.AgentStart == p.Start {
		return false
	}
	server, _ := m.host.TmuxServer()
	tracking.Learn(n, p, server)
	return true
}

// forgetReplaced forgets, on every record, the process a start of it
// replaced once no listing shows that process any more (memory only: rule
// row 2 is over for it).
func (m *State) forgetReplaced(ix *tracking.Index) {
	for _, n := range m.agentNodes() {
		if n.Process.ReplacedPID > 1 && !ix.Listed(tracking.Proc{PID: n.Process.ReplacedPID, Start: n.Process.ReplacedStart}) {
			tracking.ForgetReplaced(n)
		}
	}
}

// followKey moves a node onto the key its agent is listed under now (after
// /clear or /resume the key follows the new conversation; a start known by
// its tmux name takes its list id). An adopted agent's earlier conversation is
// kept as an ended line. It returns true when the key changed.
func (m *State) followKey(n *tree.Node, e AgentEntry) bool {
	if agentKey(n) == e.Key || e.ID == "" {
		return false
	}
	oldSession := n.ResumeID
	n.ClaudeID, n.LiveKey = e.ID, e.Key
	if n.Outside {
		m.keepOldConversation(n, oldSession, e)
	}
	return true
}

// endReplacedOutside ends every adopted node, not bound this poll, that
// lists under the key of an entry of another process (the same conversation
// started again by hand). It returns true when the tree changed.
func (m *State) endReplacedOutside(e AgentEntry, followed map[string]bool) bool {
	changed := false
	for _, n := range m.agentNodes() {
		if n.Type == tree.NodeAgent && n.Outside && !followed[n.ID] && n.LiveKey == e.Key && n.Status != tree.StatusKilled &&
			(n.Process.ClaudePID != e.PID || n.Process.ClaudeStart != e.ProcStart) {
			m.endOutside(n)
			changed = true
		}
	}
	return changed
}

// endRecord ends a node whose agent the rule says is gone. An adopted agent
// whose conversation another process runs now (the owner quit it and ran
// claude --continue in its pane) keeps nothing that could be taken for that
// live session; any other ends as dropAgentNode says.
func (m *State) endRecord(n *tree.Node, entries []AgentEntry) bool {
	if n.Outside && n.ResumeID != "" {
		for _, e := range entries {
			if e.SessionID == n.ResumeID && e.PID > 1 && e.PID != n.Process.ClaudePID {
				m.endOutside(n)
				return true
			}
		}
	}
	return m.dropAgentNode(n)
}

// StartedAgainNode is the node of an agent Arbor started again (a :restart,
// w or R) that the list does not show yet, for the row with this key: the
// node is known by its tmux name until a poll lists the new process
// (startedAs, restore.go), while the row is still a listing from before
// under the conversation's key. It finds the node only for a row that is
// provably that agent Arbor started:
//
//   - a listed process in the tmux session the node records, of the
//     conversation the node continued, that either carries Arbor's record of
//     starting the very pane and process the node records (the old process,
//     which the Agents view may take for one Arbor did not start since its pid
//     is not the one the start record names), or has ended since that listing
//     (another Arbor window restarted it: this one has no start record of the
//     new process, and the listed one is the old process); or
//   - the conversation's ended session, with no process at all.
//
// A row of any other process, such as a claude --resume of the same
// conversation in a plain terminal, is never taken for Arbor's agent: it
// keeps its own meaning (and the usual notice when Arbor has no record of it).
// "" when no node, or more than one, is that agent.
func (m *State) StartedAgainNode(key string) string {
	if n := m.startedAgainNode(key); n != nil {
		return n.ID
	}
	return ""
}

func (m *State) startedAgainNode(key string) *tree.Node {
	if key == "" || strings.HasPrefix(key, "tmux:") {
		return nil
	}
	var entry *AgentEntry
	for _, e := range m.host.ProjectAgents() {
		if e.Key == key {
			entry = &e
			break
		}
	}
	conv, folder := "", ""
	switch id, isClaude := strings.CutPrefix(key, "claude:"); {
	case entry != nil:
		if entry.Worker || entry.Runtime == tree.RuntimeCodex || entry.TmuxName == "" {
			return nil // not an agent in tmux (a plain terminal's claude, say)
		}
		conv, folder = entry.SessionID, entry.Cwd
	case isClaude:
		s := m.host.SessionByID(id)
		if s == nil || s.PID > 0 {
			return nil // a session with a live process that Arbor does not list as its own
		}
		conv, folder = s.SessionID, s.Cwd
	}
	if conv == "" {
		return nil
	}
	var hit *tree.Node
	for _, n := range m.agentNodes() {
		if !justStarted(n) && !startedAndPaused(n) || n.ResumeID != conv {
			continue
		}
		if entry != nil {
			recorded := entry.StartedHere && n.Process.TmuxPane == entry.StartedPane && n.Process.TmuxPID == entry.StartedPID
			ended := entry.PID > 1 && entry.PID != n.Process.TmuxPID && listedProcessGone(entry.PID)
			if n.Process.TmuxSession != entry.TmuxName || !recorded && !ended {
				continue // a live process Arbor has no start record of: not this agent
			}
		}
		if where := firstNonEmpty(n.WorktreePath, n.ClaudeCwd); folder != "" && where != "" && !sameFolder(realOrClean(folder), realOrClean(where)) {
			continue
		}
		if hit != nil {
			return nil // two records of one conversation: Arbor can't tell which
		}
		hit = n
	}
	return hit
}

// listedProcessGone reports whether the process of a listing has ended
// (no process has that pid now). Tests replace it.
var listedProcessGone = func(pid int) bool {
	return pid > 1 && errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// startedAndPaused is justStarted for an agent paused since: w paused it
// before any poll listed the process Arbor started.
func startedAndPaused(n *tree.Node) bool {
	return n.Type == tree.NodeAgent && !n.Outside && n.Paused && n.AgentRuntime != tree.RuntimeCodex &&
		n.Process.TmuxSession != "" && n.Process.TmuxPane != "" && n.Process.TmuxPID > 0 && agentKey(n) == "tmux:"+n.Process.TmuxSession
}

// justStarted reports whether n is an agent Arbor started in tmux (its
// session, pane and process are recorded) that is known by its tmux name: no
// poll has listed it since Arbor started it (startedAs).
func justStarted(n *tree.Node) bool {
	return n.Type == tree.NodeAgent && !n.Outside && hasProcess(n) && n.AgentRuntime != tree.RuntimeCodex &&
		n.Process.TmuxSession != "" && n.Process.TmuxPane != "" && n.Process.TmuxPID > 0 && agentKey(n) == "tmux:"+n.Process.TmuxSession
}

// addAgentNode makes the node of an agent the tree has not shown before: a
// link under the root, or a worker under its lead's node. It returns nil when
// the node can't be made (a worker whose lead has no node).
func (m *State) addAgentNode(e AgentEntry, byKey map[string]*tree.Node) *tree.Node {
	parent, kind := tree.RootID, tree.NodeAgent
	if e.Worker {
		lead := byKey[e.ParentKey]
		if lead == nil {
			return nil
		}
		parent, kind = lead.ID, tree.NodeCrewWorker
	}
	node, err := m.host.Tree().AddAgentNode(parent, e.Name, kind, e.Key)
	if err != nil {
		return nil
	}
	if kind == tree.NodeAgent {
		node.ClaudeID, node.ClaudeName, node.AgentRuntime = e.ID, e.Name, e.Runtime
	}
	return node
}

// followAgent copies an agent's state onto its node and logs the changes
// worth a line (for the links Arbor keeps, as it always did). It returns true
// when something changed.
func (m *State) followAgent(node *tree.Node, next string) bool {
	prev := node.ClaudeState
	status := agentStatus(node, next)
	if prev == next && node.Status == status {
		return false
	}
	if err := m.host.Tree().SetClaudeState(node.ID, next, status); err != nil {
		return false
	}
	if event := claudeEvent(prev, next); event != "" && node.Kept {
		// By name only: never the reason, the output, the prompt or file names.
		m.host.LogSeen("Claude session " + common.Quoted(node.ClaudeName) + " " + event)
	}
	return true
}

// dropAgentNode handles a node whose agent is gone. A link that is kept (it
// was started here, or was a bookmark) or has other agents under it stays as
// an ended link until the user deletes it; anything else just goes. It returns
// true when the tree changed.
func (m *State) dropAgentNode(n *tree.Node) bool {
	t := m.host.Tree()
	if n.Type == tree.NodeAgent && (n.Kept || len(n.ChildrenIDs) > 0) {
		if t.MarkClaudeRemoved(n.ID) != nil {
			return false
		}
		m.host.LogEvent("Claude session " + common.Quoted(n.ClaudeName) + " removed")
		return true
	}
	return m.removeMirror(n)
}

// removeMirror deletes an agent node, moving the cursor off it first.
func (m *State) removeMirror(n *tree.Node) bool {
	if m.host.CursorNode().ID == n.ID {
		m.host.SetCursor(n.ParentID)
	}
	return m.host.Tree().RemoveNode(n.ID) == nil
}

// sameFolder reports whether two folders are the same place.
func sameFolder(a, b string) bool {
	return a != "" && b != "" && filepath.Clean(a) == filepath.Clean(b)
}

// SyncReview puts the running review under the worker whose branch it looks
// at, and takes it away when the review is closed. It does not touch the
// agents, so it may run after any key or message, not only after a poll.
func (m *State) SyncReview() {
	if !m.host.AgentsPolled() {
		return
	}
	// Most key presses have no review to place: skip the work then.
	if _, _, _, open := m.host.ReviewTarget(); !open && !m.hasReviewNode() {
		return
	}
	if m.syncReview(m.host.ProjectAgents()) {
	}
}

// hasReviewNode reports whether a review node is in the tree.
func (m *State) hasReviewNode() bool {
	for _, n := range m.host.Tree().State().Nodes {
		if n.Type == tree.NodeReview {
			return true
		}
	}
	return false
}

// syncReview is SyncReview on a list of agents. It returns true when a review
// node was added or removed.
func (m *State) syncReview(entries []AgentEntry) bool {
	t := m.host.Tree()
	dir, branch, running, ok := m.host.ReviewTarget()
	var parent *tree.Node
	if ok {
		// The worker whose branch it is; else the agent working in that folder.
		byKey := map[string]*tree.Node{}
		for _, n := range m.agentNodes() {
			byKey[agentKey(n)] = n
		}
		for pass := 0; pass < 2 && parent == nil; pass++ {
			for _, e := range entries {
				if e.Worker == (pass == 0) && sameFolder(e.Worktree, dir) && byKey[e.Key] != nil {
					parent = byKey[e.Key]
					break
				}
			}
		}
	}
	changed, have := false, false
	for _, n := range m.agentNodes() {
		if n.Type != tree.NodeReview {
			continue
		}
		// Only one review node is ever kept, and only for this folder under
		// this parent; any other (an older review, a copy) goes.
		if parent != nil && !have && n.ParentID == parent.ID && n.LiveKey == "review:"+dir {
			have = true
			state := string(claudecode.StateIdle)
			if running {
				state = string(claudecode.StateWorking)
			}
			n.Title = "review " + branch
			_ = t.SetClaudeState(n.ID, state, agentStatus(n, state))
			continue
		}
		changed = m.removeMirror(n) || changed
	}
	if parent != nil && !have {
		if n, err := t.AddAgentNode(parent.ID, "review "+branch, tree.NodeReview, "review:"+dir); err == nil {
			state := string(claudecode.StateIdle)
			if running {
				state = string(claudecode.StateWorking)
			}
			_ = t.SetClaudeState(n.ID, state, agentStatus(n, state))
			changed = true
		}
	}
	return changed
}

// ---- keys ----

// StopPending reports whether the "stop it? y/n" question has the keyboard
// (or the "delete it? y/n" one, which shares it).
func (m *State) StopPending() bool { return m.stopNode != "" }

// StopPrompt is the question for the status bar.
func (m *State) StopPrompt() string {
	if m.agentDel != nil {
		return m.agentDeletePrompt()
	}
	if m.stopOutside {
		return m.outsideStopPrompt()
	}
	return ""
}

// StopKey answers the question: only y stops, any other key means never mind.
func (m *State) StopKey(msg tea.KeyMsg) tea.Cmd {
	if m.agentDel != nil {
		return m.agentDeleteKey(msg)
	}
	node := m.stopNode
	m.stopNode, m.stopName, m.stopProject = "", "", ""
	if cmd, handled := m.outsideStopKey(msg, node); handled {
		return cmd
	}
	m.host.SetNotice("Not stopped")
	return nil
}

// firstNonEmpty is the first of the strings that is not empty.
func firstNonEmpty(texts ...string) string {
	for _, t := range texts {
		if t != "" {
			return t
		}
	}
	return ""
}
