package agentops

import (
	"errors"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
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
func agentKey(n *tree.Node) string { return tracking.RecordKey(n) }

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
		if tracking.BindsByProcess(n) && n.ClaudeID != "" {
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
	if !m.host.AgentsPolled() && !m.claudeListUnknown() {
		return // no list has worked yet, so there is nothing to judge by
	}
	defer func() {
		if !m.claudeListUnknown() {
			m.book().syncs++
		}
	}() // one more poll judged (restore.go restoreEarly)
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
	if m.healCutStops() {
		structural = true
		m.host.Persist()
	}
	if m.healCutStarts() {
		structural = true
		m.host.Persist()
	}

	project := m.host.Project().ID
	claudeUnknown := m.claudeListUnknown()
	allEntries, proven := m.takeProofs(project, m.host.ProjectAgents(), polledAt)
	listed := map[string]AgentEntry{}
	for _, e := range allEntries {
		listed[e.Key] = e
	}
	nameTaken := map[string]bool{}
	var records []tracking.SyncRecord
	for _, n := range m.agentNodes() {
		if n.Type == tree.NodeReview || n.Status == tree.StatusFolded {
			continue // a review is placed by syncReview; a folded branch is only a record now
		}
		if claudeUnknown && claudeRecord(n) {
			continue
		}
		if key := agentKey(n); key != "" {
			n.LiveKey = key
		}
		if tracking.FollowsNothing(n) {
			continue // a program this build can't see alive: the poll never ends or changes its record (tracking.FollowsNothing)
		}
		r := m.syncRecord(project, n, polledAt)
		if m.nameTaken(project, n, r, listed[r.Key]) {
			r.Key, nameTaken[n.ID] = "", true
		}
		records = append(records, r)
	}
	entries := allEntries
	if claudeUnknown {
		entries = nil
		for _, e := range allEntries {
			if !programs.ByRuntime(e.Runtime).IsClaudeCode() {
				entries = append(entries, e)
			}
		}
	}
	m.forgetUnprovenWaits(allEntries)
	var listings []tracking.SyncListing
	for _, e := range entries {
		l := tracking.SyncListing{Key: e.Key, ListID: e.ID, ByKey: e.Worker || !tracking.ListsByProcess(e.Runtime) || e.ID == "", Conv: e.SessionID}
		if e.TmuxName != "" {
			l.TmuxKey = "tmux:" + e.TmuxName
		}
		if !l.ByKey && e.TmuxName != "" {
			l.NoProc = e.PID <= 1
		}
		listings = append(listings, l)
	}
	ix := m.host.TrackIndex()
	m.forgetReplaced(ix, polledAt)
	plan := tracking.Reconcile(ix, project, records, listings, m.host.MissesToRemove(), m.countMiss(nameTaken))

	folders := sharedFolders(entries)
	var learners []learner
	byKey := map[string]*tree.Node{} // the node each listing went to this poll (a worker's lead is found here)
	followed := map[string]bool{}
	qualifying, recorded := map[tracking.Pane]int{}, map[tracking.Pane]bool{}
	for _, e := range entries {
		qualifying[m.startedPane(e)]++
	}
	for _, e := range entries {
		var node *tree.Node
		startPane := m.startedPane(e)
		heldStart := e.PID != e.StartedPID && (recorded[startPane] || ix.StartHeld(startPane, e.ID))
		match := plan.Listings[e.Key]
		if match.Step == tracking.Make && m.leftBehind(e, polledAt) {
			continue
		}
		if owner := m.pausedOwnerRuns(e, match, followed, polledAt); owner != nil {
			match, structural = tracking.Match{Step: tracking.Follow, Node: owner.ID}, true
		}
		byRule, waiting := match.ByRule, false
		switch match.Step {
		case tracking.Skip:
			continue // its record is in another project, in a conflict, a process Arbor just replaced, or one a start again is bringing back
		case tracking.Follow:
			if node = t.Get(match.Node); node == nil {
				continue
			}
			structural = m.followKey(node, e) || structural
			structural = m.runsAgain(node, e) || structural
			structural = m.followPane(node, e) || structural
			structural = m.learn(ix, project, node) || structural
		case tracking.Make:
			if !e.Outside && !e.Worker && m.host.WaitsToBeRecorded(e.TmuxName) {
				continue // its whole record waits for its project's lock (agentsview recordWorktreeStart)
			}
			if !e.Outside && !e.Worker && e.StartedHere && e.PID > 1 && e.ProcStart == "" && tracking.ListsByProcess(e.Runtime) {
				if e.ProcStart = ix.Proc(e.ID).Start; e.ProcStart == "" {
					continue
				}
			}
			if m.waitsUnproven(e, ix) {
				continue
			}
			taken, refused, why := m.startRecordOf(e, entries, followed)
			if node = taken; node != nil {
				waiting, heldStart = true, false
				structural = true
				break
			}
			if heldStart {
				continue
			}
			if b := m.book(); refused != nil && !b.declined[refused.ID] {
				if b.declined == nil {
					b.declined = map[string]bool{}
				}
				b.declined[refused.ID] = true
				m.host.LogEvent(why)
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
			if node = m.pausedRecordOf(e, followed); node == nil {
				node = m.endedRecordOf(e)
			}
			if node == nil {
				if node = m.addAgentNode(e, byKey); node == nil {
					continue
				}
			}
			structural = true
		}
		byKey[e.Key], followed[node.ID] = node, true
		m.noteBound(node, e)
		if node.Type == tree.NodeAgent && node.Status == tree.StatusKilled {
			if t.ReviveAgent(node.ID) == nil { // an ended link whose agent is back
				structural = true
			}
		}
		// The Agents view sets StartedHere only for the very process its start
		// journal names (its pane and process: tracking.OriginOf row 3), or
		// whose marks prove Arbor started it (row 4).
		started := e.StartedHere && !heldStart && (!proven[e.Key] || recordsNothing(node))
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
			listed := tracking.Proc{PID: e.PID, Start: e.ProcStart}
			first := tracking.Proc{PID: e.StartedPID, Start: e.StartedStart}
			learn := tracking.LearnsAtStart(first, listed, e.SessionID, e.StartedConv, qualifying[startPane])
			tracking.WriteStarted(node, tracking.Written{Pane: tracking.Pane{Server: startPane.Server, Session: e.TmuxName, ID: e.StartedPane, First: first}, At: time.Now()}, listed, learn) // a new process
			recorded[startPane] = true
			node.Kept = true
			structural = true
		}
		if waiting {
			tracking.Learn(node, tracking.Proc{PID: e.PID, Start: e.ProcStart}, node.Process.ProcServer)
			node.Kept = true
		}
		if started && !node.Outside && node.Type == tree.NodeAgent && node.Process.TmuxSession == e.TmuxName && node.Process.TmuxPID == e.StartedPID {
			// What it was started with (skip, model, folder), for a restore. A
			// worktree agent's node has its tmux record from the start already.
			structural = recordStartedWith(node, e) || structural // restore.go
			structural = m.followReport(node, e) || structural
		}
		if node.Type == tree.NodeAgent && !e.Outside && node.Process.TmuxSession == e.TmuxName {
			structural = tracking.WholeAgain(node, e.SessionFlags) || structural
		}
		structural = m.learnReported(node) || structural
		structural = m.followShown(node, e) || structural
		if l, ok := m.conversationLearner(node, e, folders[filepath.Clean(e.Worktree)] > 1); ok {
			learners = append(learners, l)
		}
		node.ByHand = e.ByHand && !node.Kept
		m.host.ForgetMiss(node.ID)
		structural = m.notGone(node) || structural
		delete(m.book().legacyWaits, node.ID)
		delete(m.book().unprovenWaits, e.Key)
		m.markSeen(node)
		if node.Paused {
			continue // a paused agent is stopped on purpose; whatever the list says of it, it stays "paused"
		}
		structural = m.followOwn(node, e, byRule) || structural // what a restore needs, saved when it changes (restore.go)
		structural = followModel(node, e) || structural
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
	m.book().dropUnbound(entries, followed)
	structural = m.learnConversations(learners, polledAt, allEntries) || structural

	structural = m.syncReview(allEntries) || structural

	for _, n := range m.agentNodes() { // deepest first
		if n.Type == tree.NodeReview || n.Status == tree.StatusFolded || followed[n.ID] || tracking.FollowsNothing(n) {
			continue
		}
		if claudeUnknown && claudeRecord(n) {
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
				structural = m.dropAgentNode(n, recordKept) || structural
			}
			continue
		}
		fate := plan.Fates[n.ID]
		if fate == tracking.StoppedByRestart && nameTaken[n.ID] {
			fate = tracking.Ended
		}
		switch fate {
		case tracking.Running: // bound to a listing not on this project's list: it still runs
			m.host.ForgetMiss(n.ID)
			structural = m.notGone(n) || structural
			if sg, ok := ix.Sighting(project, n.ID); ok {
				if s := m.host.SessionByID(sg.ListID); s != nil {
					changed = m.followAgent(n, string(s.State)) || changed
				}
			}
		case tracking.StoppedByRestart: // kept for R, not ended
			structural = m.markStoppedByRestart(n) || structural
		case tracking.Ended:
			m.host.ForgetMiss(n.ID)
			structural = m.keepsInBackground(n) || m.endRecord(n, entries) || structural
		case tracking.Missing:
			structural = m.backgroundOnly(n) == "" && m.noteGone(n) || structural
		case tracking.Unchanged, tracking.Wait:
		}
	}
	if structural {
		m.host.Persist()
	}
	if structural || changed {
	}
}

func listedAgent(e AgentEntry) boundAgent {
	b := boundAgent{key: e.Key, conv: e.SessionID, pane: e.Pane, proc: tracking.Proc{PID: e.PID, Start: e.ProcStart}}
	if e.PID <= 1 && e.ListedPanePID > 1 {
		b.pane, b.proc = e.ListedPane, tracking.Proc{PID: e.ListedPanePID, Start: e.ListedPaneStart}
	}
	return b
}

func (b boundAgent) lists(now boundAgent) bool {
	if b.proc.PID > 1 && now.proc.PID > 1 {
		return b.proc.PID == now.proc.PID && sameIfKnown(b.proc.Start, now.proc.Start)
	}
	return b.key == now.key && sameIfKnown(b.pane, now.pane) && sameIfKnown(b.conv, now.conv)
}

func (m *State) noteBound(n *tree.Node, e AgentEntry) {
	if n.Type != tree.NodeAgent {
		return
	}
	b := m.book()
	if b.bound == nil {
		b.bound = map[string]boundAgent{}
	}
	a := listedAgent(e)
	a.node = n.ID
	b.bound[e.Key] = a
}

func (b *Book) dropUnbound(entries []AgentEntry, followed map[string]bool) {
	listed := map[string]bool{}
	for _, e := range entries {
		listed[e.Key] = true
	}
	for key, a := range b.bound {
		if !listed[key] || a.left.IsZero() && !followed[a.node] {
			delete(b.bound, key)
		}
	}
}

func (b *Book) NoteLeft(t *tree.Manager) {
	for key, a := range b.bound {
		if a.left.IsZero() && !stillHolds(t.Get(a.node), a) {
			a.left = time.Now()
			b.bound[key] = a
		}
	}
}

func stillHolds(n *tree.Node, a boundAgent) bool {
	if n == nil || !tracking.LiveClaim(n) {
		return false
	}
	held := n.Process.TmuxPID
	if tracking.BindsByProcess(n) {
		held = tracking.FactsOf("", n, false).Claude.PID
	}
	return held <= 1 || a.proc.PID <= 1 || held == a.proc.PID
}

func (m *State) leftBehind(e AgentEntry, polledAt time.Time) bool {
	if e.Worker || polledAt.IsZero() {
		return false
	}
	now, b := listedAgent(e), m.book()
	for key, a := range b.bound {
		if !a.lists(now) {
			continue
		}
		if a.left.IsZero() {
			a.left = time.Now()
			b.bound[key] = a
		}
		return !polledAt.After(a.left)
	}
	return false
}

func (m *State) startedPane(e AgentEntry) tracking.Pane {
	server := e.StartedServer
	if server == "" {
		server, _ = m.host.TmuxServer()
	}
	return tracking.Pane{Server: server, ID: e.StartedPane, First: tracking.Proc{PID: e.StartedPID, Start: e.StartedStart}}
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
			!n.Kept || !tracking.BindsByProcess(n) || n.ResumeID != e.SessionID || n.Process.TmuxSession != e.TmuxName {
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

func (m *State) pausedRecordOf(e AgentEntry, followed map[string]bool) *tree.Node {
	if !e.Outside || e.Worker || !programs.ByRuntime(e.Runtime).Allows(programs.BringBack) || e.SessionID == "" || e.PID <= 1 || e.ProcStart == "" {
		return nil
	}
	project := m.host.Project().ID
	var hit *tree.Node
	for _, n := range m.agentNodes() {
		if n.Type != tree.NodeAgent || !programs.ByRuntime(n.AgentRuntime).Allows(programs.BringBack) || !n.Paused || !n.Kept || n.Outside || followed[n.ID] || n.ResumeID != e.SessionID ||
			n.WorktreePath != "" || n.Process.TmuxPane != "" || n.Process.TmuxPID != 0 || n.Process.AgentPID != 0 || n.Process.ClaudePID != 0 ||
			m.book().stopping[n.ID] || m.startClaimed(n, project) {
			continue
		}
		if hit != nil {
			return nil
		}
		hit = n
	}
	if hit == nil || hit.Status == tree.StatusKilled && m.host.Tree().ReviveAgent(hit.ID) != nil {
		return nil
	}
	tracking.ClearProcess(hit)
	hit.Paused = false
	hit.ClaudeID, hit.LiveKey = e.ID, e.Key
	m.host.LogEvent("Agent " + common.Quoted(agentName(hit)) + " runs again (its conversation was continued outside Arbor): its paused record follows it")
	return hit
}

func (m *State) pauseJoined(n *tree.Node) bool {
	if n.Type != tree.NodeAgent || !programs.ByRuntime(n.AgentRuntime).Allows(programs.BringBack) || tracking.SharedFolderRefusal(n) != "" ||
		programs.ByRuntime(n.AgentRuntime).Learns(programs.ConversationNamed) || !n.Outside || !n.Kept || n.Paused || n.WorktreePath != "" || n.ResumeID == "" || n.Status == tree.StatusKilled {
		return false
	}
	session := n.Process.TmuxSession
	tracking.Unadopt(n)
	tracking.ClearProcess(n)
	tracking.Holding(n, session)
	n.Paused = true
	n.ClaudeID, n.LiveKey = "", ""
	_ = m.host.Tree().SetClaudeState(n.ID, "paused", tree.StatusIdle)
	m.host.ForgetMiss(n.ID)
	m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + " ended outside Arbor: it is paused again, w resumes it")
	return true
}

func (m *State) startRecordOf(e AgentEntry, entries []AgentEntry, followed map[string]bool) (taken, refused *tree.Node, why string) {
	if e.Outside || e.Worker || !e.StartedHere || e.TmuxName == "" || e.Pane == "" || e.PanePID <= 1 || e.PID == e.PanePID ||
		e.StartedConv != "" && e.SessionID != e.StartedConv {
		return nil, nil, ""
	}
	server, known := m.host.TmuxServer()
	if !known {
		server = ""
	}
	alone := true
	for _, o := range entries {
		if o.Key != e.Key && o.Pane == e.Pane && o.PanePID == e.PanePID {
			alone = false
		}
	}
	var hit *tree.Node
	for _, n := range m.agentNodes() {
		p := n.Process
		if n.Type != tree.NodeAgent || n.Status == tree.StatusKilled || n.Outside || n.Paused || followed[n.ID] ||
			p.TmuxSession != e.TmuxName || p.TmuxPane != e.Pane || p.TmuxPID != e.PanePID {
			continue
		}
		no := ""
		switch {
		case n.ClaudeID != "tmux:"+e.TmuxName || p.AgentPID != p.TmuxPID:
			no = "it already holds a claude"
		case !alone:
			no = "another claude shares its pane"
		case !sameIfKnown(p.PaneStart, e.PaneStart):
			no = "the pane's process started at " + common.Quoted(e.PaneStart) + " by the poll, " + common.Quoted(p.PaneStart) + " by the record"
		case !sameIfKnown(p.ProcServer, server):
			no = "the tmux server is " + common.Quoted(server) + " now, " + common.Quoted(p.ProcServer) + " in the record"
		case !sameIfKnown(n.ResumeID, e.SessionID):
			no = "the listing is in conversation " + common.Quoted(e.SessionID) + ", the record in " + common.Quoted(n.ResumeID)
		}
		if no != "" {
			if refused == nil {
				refused, why = n, "Agent "+common.Quoted(agentName(n))+"'s start record did not take its claude (pid "+strconv.Itoa(e.PID)+"): "+no
			}
			continue
		}
		if hit != nil {
			return nil, nil, ""
		}
		hit = n
	}
	if hit != nil {
		hit.ClaudeID, hit.LiveKey = e.ID, e.Key
		return hit, nil, ""
	}
	return nil, refused, why
}

func sameIfKnown(a, b string) bool { return a == "" || b == "" || a == b }

var unprovenWaitPolls = 5

func (m *State) forgetUnprovenWaits(entries []AgentEntry) {
	b := m.book()
	if len(b.unprovenWaits) == 0 {
		return
	}
	listed := map[string]bool{}
	for _, e := range entries {
		listed[e.Key] = true
	}
	if b.unprovenMissed == nil {
		b.unprovenMissed = map[string]int{}
	}
	for key := range b.unprovenWaits {
		if listed[key] {
			delete(b.unprovenMissed, key)
			continue
		}
		if b.unprovenMissed[key]++; b.unprovenMissed[key] >= unprovenWaitPolls {
			delete(b.unprovenWaits, key)
			delete(b.unprovenMissed, key)
		}
	}
}

func (m *State) startRecordWaitsIn(e AgentEntry) bool {
	for _, n := range m.agentNodes() {
		p := n.Process
		if n.Type == tree.NodeAgent && n.Status != tree.StatusKilled && !n.Outside && !n.Paused &&
			p.TmuxSession == e.TmuxName && p.TmuxPane == e.Pane && p.TmuxPID == e.PanePID && p.AgentPID == p.TmuxPID && n.ClaudeID == "tmux:"+e.TmuxName {
			return true
		}
	}
	return false
}

func (m *State) waitsUnproven(e AgentEntry, ix *tracking.Index) bool {
	if e.Outside || e.Worker || e.StartedHere || e.TmuxName == "" || e.Pane == "" || e.PanePID <= 1 || e.PID <= 1 || e.PID == e.PanePID ||
		e.ProcStart != "" || !tracking.ListsByProcess(e.Runtime) || ix.Proc(e.ID).Start != "" || !m.startRecordWaitsIn(e) {
		return false
	}
	b := m.book()
	if b.unprovenWaits == nil {
		b.unprovenWaits = map[string]int{}
	}
	b.unprovenWaits[e.Key]++
	return b.unprovenWaits[e.Key] <= unprovenWaitPolls
}

// legacyWaitPolls is how many polls in a row a record of an earlier build
// waits on a live pid no listing is bound to (a var so tests can shorten it).
var legacyWaitPolls = 20

// syncRecord is what the poll's sync reads about one node (tracking.Reconcile):
// its facts for the rule, and for the fate table what ps says of the process it
// records and what this run saw of it.
func (m *State) syncRecord(project string, n *tree.Node, polledAt time.Time) tracking.SyncRecord {
	r := tracking.SyncRecord{Key: n.LiveKey, Asked: n.AskedName, ProcKnown: true, HereOnly: n.Outside,
		// An agent the owner ended or deleted never comes back by its key.
		Ended: n.Status == tree.StatusKilled && !n.Paused && !n.StoppedByRestart && !n.EndedByYou}
	if tracking.BindsByProcess(n) {
		r.Facts = tracking.FactsOf(project, n, false)
		// Only a record with no live process can be started again (paused,
		// stopped by a restart, ended): only those are looked at.
		r.Starting = !r.Facts.Live && (m.startClaimed(n, project) || m.book().cut.held[n.ID])
	} else {
		// A Codex agent or a crew worker: no process the rule binds; it
		// follows the row of its key. (A program this build can't see alive
		// never gets here: SyncClaudeNodes leaves its record alone.)
		r.ByKey = true
		r.Facts = tracking.RecordFacts{Project: project, Node: n.ID, ListID: n.ClaudeID, Live: !n.Paused && !n.StoppedByRestart &&
			!n.EndedByYou && n.Status != tree.StatusKilled && n.Status != tree.StatusFolded, Pane: tracking.Pane{Session: n.Process.TmuxSession}}
		r.Starting = !r.Facts.Live && (m.startClaimed(n, project) || m.book().cut.held[n.ID])
		r.PausedAfterPoll = m.pausedAfter(n, polledAt)
		r.Paused = n.Paused || r.PausedAfterPoll
		r.StartedSincePause = n.Paused && m.book().startedUnder[n.ID]
		if restartCandidate(n) && n.Process.TmuxPID > 1 {
			if gone, known := m.host.ProcessGone(n.Process.TmuxPID, n.Process.ClaudeStart); known && gone {
				r.Gone, r.CanResume = true, true
			}
		}
	}
	if tracking.BindsByProcess(n) && !n.Outside && n.Process.TmuxSession != "" && n.Process.TmuxPID > 1 {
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
	r.WrittenAfterPoll = tracking.WrittenAfter(n, polledAt)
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
	tracking.LearnAgain(n, p, server)
	return true
}

func (m *State) pausedAfter(n *tree.Node, polledAt time.Time) bool {
	return (n.Paused || n.StoppedByRestart) && (m.book().stopping[n.ID] || m.book().stops.under[n.ID] || !polledAt.IsZero() && m.book().pausedAt[n.ID].After(polledAt))
}

// forgetReplaced forgets, on every record, the process a start of it
// replaced once no listing shows that process any more (memory only: rule
// row 2 is over for it). A poll that began before the record was paused,
// or before its new process was written, can't say so.
func (m *State) forgetReplaced(ix *tracking.Index, polledAt time.Time) {
	for _, n := range m.agentNodes() {
		if n.Process.ReplacedPID > 1 && !m.pausedAfter(n, polledAt) && !tracking.WrittenAfter(n, polledAt) && !ix.Listed(tracking.Proc{PID: n.Process.ReplacedPID, Start: n.Process.ReplacedStart}) {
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
			if !m.pauseJoined(n) {
				m.endOutside(n)
			}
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
	if m.pauseJoined(n) {
		return true
	}
	if n.Outside && n.ResumeID != "" {
		for _, e := range entries {
			if e.SessionID == n.ResumeID && e.PID > 1 && e.PID != n.Process.ClaudePID {
				m.endOutside(n)
				return true
			}
		}
	}
	return m.dropAgentNode(n, processGone)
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
	switch id, isClaude := programs.ClaudeKeyID(key); {
	case entry != nil:
		if entry.Worker || !tracking.ListsByProcess(entry.Runtime) || entry.TmuxName == "" {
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
	return tracking.BindsByProcess(n) && !n.Outside && n.Paused &&
		n.Process.TmuxSession != "" && n.Process.TmuxPane != "" && n.Process.TmuxPID > 0 && agentKey(n) == "tmux:"+n.Process.TmuxSession
}

// justStarted reports whether n is an agent Arbor started in tmux (its
// session, pane and process are recorded) that is known by its tmux name: no
// poll has listed it since Arbor started it (startedAs).
func justStarted(n *tree.Node) bool {
	return tracking.BindsByProcess(n) && !n.Outside && hasProcess(n) &&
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
		m.host.LogSeen(sessionWord(node) + " " + common.Quoted(node.ClaudeName) + " " + event)
	}
	return true
}

// dropAgentNode handles a node whose agent is gone. A link that is kept (it
// was started here, or was a bookmark) or has other agents under it stays as
// an ended link until the user deletes it; anything else just goes. It returns
// true when the tree changed.
func (m *State) dropAgentNode(n *tree.Node, why endWhy) bool {
	t := m.host.Tree()
	if n.Type == tree.NodeAgent && (n.Kept || len(n.ChildrenIDs) > 0) {
		if t.MarkClaudeRemoved(n.ID) != nil {
			return false
		}
		m.host.LogEvent(endedRecordLine(n, why))
		return true
	}
	return m.removeMirror(n)
}

func sessionWord(n *tree.Node) string {
	if k := programs.ByRuntime(n.AgentRuntime); !k.IsClaudeCode() {
		return k.Name + " agent"
	}
	return "Claude session"
}

type endWhy int

const (
	processGone endWhy = iota
	recordKept
)

func endedRecordLine(n *tree.Node, why endWhy) string {
	if programs.ByRuntime(n.AgentRuntime).IsClaudeCode() {
		return "Claude session " + common.Quoted(n.ClaudeName) + " removed"
	}
	if why == processGone {
		return sessionWord(n) + " " + common.Quoted(n.ClaudeName) + ": its process is gone, so its record in Arbor ended"
	}
	return sessionWord(n) + " " + common.Quoted(n.ClaudeName) + ": its record in Arbor ended (the program itself is not stopped)"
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
func (m *State) StopPending() bool { return m.stopNode != "" || m.endedAsk != nil }

func (m *State) QuestionOpen() bool {
	return m.stopNode != "" || m.endedAsk != nil || len(m.restoreAsk) > 0 || m.fold != nil && !m.fold.working()
}

// StopPrompt is the question for the status bar.
func (m *State) StopPrompt() string {
	if m.endedAsk != nil {
		return m.endedAllPrompt()
	}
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
	if m.endedAsk != nil {
		return m.endedAllKey(msg)
	}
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

type claudeListHost interface {
	ClaudeListUnknown() bool
}

func claudeRecord(n *tree.Node) bool {
	return (n.Type == tree.NodeAgent || n.Type == tree.NodeCrewWorker) && programs.ByRuntime(n.AgentRuntime).IsClaudeCode()
}

func (m *State) claudeListUnknown() bool {
	h, ok := m.host.(claudeListHost)
	return ok && h.ClaudeListUnknown()
}

// notePaused notes when record n was paused in this window (Book.pausedAt).
func (m *State) notePaused(n *tree.Node) {
	b := m.book()
	if b.pausedAt == nil {
		b.pausedAt = map[string]time.Time{}
	}
	b.pausedAt[n.ID] = time.Now()
	delete(b.startedUnder, n.ID)
}

// noteOwnStart notes the process just written onto n by a start of this
// window (Book.ownStart).
func (m *State) noteOwnStart(n *tree.Node) {
	if tracking.BindsByProcess(n) {
		return
	}
	if n.Process.TmuxPane == "" || n.Process.TmuxPID <= 0 {
		return
	}
	b := m.book()
	if b.ownStart == nil {
		b.ownStart = map[string]string{}
	}
	b.ownStart[n.ID] = ownStartOf(n.Process.TmuxPane, n.Process.TmuxPID)
}

func ownStartOf(pane string, pid int) string { return pane + "\x00" + strconv.Itoa(pid) }

// startedUnlisted reports whether n runs in the pane and process this window
// started it in (Book.ownStart) while the listing does not show that pane
// yet (listed is the pane the listing shows under its row key).
func (m *State) startedUnlisted(n *tree.Node, listed string) bool {
	if tracking.BindsByProcess(n) {
		return false
	}
	if n.Outside || listed == n.Process.TmuxPane || n.Process.TmuxPane == "" {
		return false
	}
	return m.book().ownStart[n.ID] == ownStartOf(n.Process.TmuxPane, n.Process.TmuxPID)
}

// noteStartedAgain notes that this window started paused record n again
// and its start may have run (Book.startedUnder).
func (m *State) noteStartedAgain(n *tree.Node) {
	b := m.book()
	if b.startedUnder == nil {
		b.startedUnder = map[string]bool{}
	}
	b.startedUnder[n.ID] = true
}

// startAnswered notes the answer err of this window's start again of record
// n: an error that does not prove nothing of the start runs
// (tmuxdesk.StartedNothing) leaves n started again since its pause; any
// other answer leaves it not.
func (m *State) startAnswered(n *tree.Node, err error) {
	if err != nil && !tmuxdesk.StartedNothing(err) {
		m.noteStartedAgain(n)
		return
	}
	delete(m.book().startedUnder, n.ID)
}

// runsAgain takes a paused record of an agent followed by its row key off
// pause when the poll lists that key after this window started it again
// (tracking.SyncRecord.Paused, StartedSincePause): the agent runs again under its own name, in the pane the poll found it in, and the
// record is its row's. It returns true when the record changed.
func (m *State) runsAgain(n *tree.Node, e AgentEntry) bool {
	if tracking.BindsByProcess(n) {
		return false
	}
	if !n.Paused || n.Type != tree.NodeAgent || e.TmuxName == "" {
		return false
	}
	n.Paused = false
	delete(m.book().pausedAt, n.ID)
	delete(m.book().startedUnder, n.ID)
	if e.Pane != "" {
		writeListed(n, e, tracking.Pane{Session: e.TmuxName, ID: e.Pane, First: tracking.Proc{PID: e.PanePID}})
	} else if pane, ok := m.paneResumes(n, e); ok {
		writeListed(n, e, pane)
	}
	_ = m.host.Tree().SetClaudeState(n.ID, "", tree.StatusIdle)
	m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + " runs again under its own name: its paused record follows it")
	return true
}

func writeListed(n *tree.Node, e AgentEntry, pane tracking.Pane) {
	write := tracking.WriteFound
	if arborStarted(e, pane) {
		write = tracking.WriteProcess
	}
	write(n, tracking.Written{Pane: pane, At: time.Now()})
}

func arborStarted(e AgentEntry, pane tracking.Pane) bool {
	is := func(id string, pid int) bool { return id != "" && pid > 1 && id == pane.ID && pid == pane.First.PID }
	return is(e.Marked.ID, e.Marked.First.PID) || is(e.Proven.Pane.ID, e.Proven.Pane.First.PID) || e.StartedHere && is(e.StartedPane, e.StartedPID)
}

func (m *State) paneResumes(n *tree.Node, e AgentEntry) (tracking.Pane, bool) {
	pane := tracking.Pane{Session: e.TmuxName, ID: e.ListedPane, First: tracking.Proc{PID: e.ListedPanePID, Start: e.ListedPaneStart}}
	resumes := programs.ByRuntime(n.AgentRuntime).Resumes(e.ListedPaneArgv, n.ResumeID)
	if e.Below.First.PID > 1 {
		pane, resumes = e.Below, e.RunsConv == n.ResumeID
	}
	if n.ResumeID == "" || !resumes || pane.Session == "" || pane.ID == "" || pane.First.PID <= 1 || pane.First.Start == "" {
		return tracking.Pane{}, false
	}
	server, known := m.host.TmuxServer()
	if !known || server == "" || n.Process.ProcServer != "" && n.Process.ProcServer != server {
		return tracking.Pane{}, false
	}
	for _, o := range m.agentNodes() {
		if o.ID != n.ID && o.Process.TmuxPane == pane.ID && o.Process.TmuxPID == pane.First.PID {
			return tracking.Pane{}, false
		}
	}
	pane.Server = server
	return pane, true
}

func (m *State) pauseLeftPane(n *tree.Node, e AgentEntry) bool {
	if n.ResumeID == "" || e.RunsConv == n.ResumeID || e.ListedPane == "" || e.ListedPanePID <= 1 || e.ListedPanePID == n.Process.TmuxPID || len(e.ListedPaneArgv) == 0 ||
		programs.ByRuntime(n.AgentRuntime).Resumes(e.ListedPaneArgv, n.ResumeID) {
		return false
	}
	n.Paused = true
	m.notePaused(n)
	_ = m.host.Tree().SetClaudeState(n.ID, "paused", tree.StatusIdle)
	m.host.ForgetMiss(n.ID)
	m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + ": the process its record held is gone and the program now in pane " + e.ListedPane + " of " + common.Quoted(e.TmuxName) +
		" does not resume its conversation " + n.ResumeID + ", so it is paused; w resumes it")
	return true
}

func (m *State) followPane(n *tree.Node, e AgentEntry) bool {
	p := n.Process
	switch {
	case tracking.BindsByProcess(n), n.Type != tree.NodeAgent, n.Outside, !tracking.LiveClaim(n):
		return false
	case p.TmuxPane == "" || p.TmuxPID <= 1:
		return false
	case p.TmuxPane == e.ListedPane && p.TmuxPID == e.ListedPanePID:
		return false
	case !ProcessGone(p.TmuxPID):
		return false
	}
	pane, ok := m.paneResumes(n, e)
	if !ok {
		return m.pauseLeftPane(n, e)
	}
	writeListed(n, e, pane)
	m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + ": the process its record held is gone and the " + programs.ByRuntime(n.AgentRuntime).Program + " in pane " + pane.ID + " of " + common.Quoted(pane.Session) +
		" resumes its conversation " + n.ResumeID + ", so its record now holds that pane")
	return true
}
