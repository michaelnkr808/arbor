package agentops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// These tests give the Tree a fake Host that serves a list of agents, as the
// Agents view would after a poll. They check which nodes exist, how they nest,
// that they follow the agents, what is saved, and what the keys do. The
// answering itself is the Agents view's and is tested there (and, whole, in
// internal/app).

func keyOf(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// polled readies the fake as after a poll that worked, serving these agents.
func polled(h *fakeHost, entries ...AgentEntry) {
	h.polled = true
	h.entries = entries
}

func lead(id, name, state string) AgentEntry {
	return AgentEntry{Key: "claude:" + id, Runtime: tree.RuntimeClaude, ID: id, Name: name, State: state, TmuxName: name}
}

func workerOf(leadID, id, name, state string) AgentEntry {
	return AgentEntry{Key: "worker:" + leadID + ":" + id, ParentKey: "claude:" + leadID, Worker: true, Runtime: tree.RuntimeClaude, Name: name, State: state}
}

// nodeWithKey finds the agent node that mirrors a row key.
func nodeWithKey(t *testing.T, h *fakeHost, key string) *tree.Node {
	t.Helper()
	for _, n := range h.tree.State().Nodes {
		if n.Type.IsAgent() && (n.LiveKey == key || agentKey(n) == key) {
			return n
		}
	}
	t.Fatalf("no node for %q", key)
	return nil
}

// startedNode adds a link to a Claude agent Arbor started under the root:
// kept, so it stays after its agent ends.
func startedNode(t *testing.T, h *fakeHost, parentID, name, id, worktree, state string) *tree.Node {
	t.Helper()
	n, err := h.tree.AddAgentNode(parentID, name, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.ClaudeName, n.ClaudeWorktree, n.ClaudeState = id, name, worktree, state
	n.AgentRuntime, n.Kept = tree.RuntimeClaude, true
	return n
}

func TestEveryAgentOfTheProjectGetsANode(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h,
		lead("L1", "lead-one", "working"),
		AgentEntry{Key: "codex:cx", Runtime: tree.RuntimeCodex, ID: "cx", Name: "cx", State: "idle"},
		lead("S2", "solo", "idle"))
	st.SyncClaudeNodes(time.Now())

	if kids := h.tree.Children(tree.RootID); len(kids) != 3 {
		t.Fatalf("the root has %d children, want three agents", len(kids))
	}
	cx := nodeWithKey(t, h, "codex:cx")
	if cx.Type != tree.NodeAgent || cx.AgentRuntime != tree.RuntimeCodex || cx.ClaudeID != "cx" || cx.ParentID != tree.RootID || cx.Kept {
		t.Errorf("the Codex node = %+v", cx)
	}
	if n := nodeWithKey(t, h, "claude:L1"); n.Title != "lead-one" || n.AgentRuntime != tree.RuntimeClaude || n.ClaudeID != "L1" {
		t.Errorf("the Claude node = %+v", n)
	}
	// Another sync adds nothing.
	st.SyncClaudeNodes(time.Now())
	if len(h.tree.Children(tree.RootID)) != 3 {
		t.Error("a second sync added nodes again")
	}
	if h.saves == 0 {
		t.Error("new nodes were not saved")
	}
}

func TestWorkersNestUnderTheirLeadAndAReviewUnderItsWorker(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	w := workerOf("L1", "w1", "write docs", "working")
	w.Worktree = "/work/trees/agent-w1"
	polled(h, lead("L1", "lead-one", "working"), w, workerOf("L1", "w2", "fix bug", "done"))
	st.SyncClaudeNodes(time.Now())

	leadNode := nodeWithKey(t, h, "claude:L1")
	w1 := nodeWithKey(t, h, "worker:L1:w1")
	if w1.Type != tree.NodeCrewWorker || w1.ParentID != leadNode.ID || nodeWithKey(t, h, "worker:L1:w2").ParentID != leadNode.ID {
		t.Fatalf("the workers are not under their lead: %+v", w1)
	}
	if got := len(h.tree.Children(leadNode.ID)); got != 2 {
		t.Errorf("the lead has %d children, want its 2 workers", got)
	}

	// A review started on the worker's branch nests under that worker.
	h.reviewDir, h.reviewBranch, h.reviewRunning = "/work/trees/agent-w1/", "worktree-agent-w1", true
	st.SyncReview()
	reviews := h.tree.Children(w1.ID)
	if len(reviews) != 1 || reviews[0].Type != tree.NodeReview || !strings.Contains(reviews[0].Title, "worktree-agent-w1") {
		t.Fatalf("the worker's children = %+v", reviews)
	}
	if reviews[0].ClaudeState != "working" || reviews[0].Status != tree.StatusRunning {
		t.Errorf("the running review shows %s/%s", reviews[0].ClaudeState, reviews[0].Status)
	}
	// Its findings are on screen: the node stays, no longer working.
	h.reviewRunning = false
	st.SyncReview()
	if len(h.tree.Children(w1.ID)) != 1 || reviews[0].ClaudeState != "idle" {
		t.Errorf("shown review: %d children, state %q", len(h.tree.Children(w1.ID)), reviews[0].ClaudeState)
	}
	st.SyncReview()
	if len(h.tree.Children(w1.ID)) != 1 {
		t.Error("syncing again made a second review node")
	}
	// Closed: it goes.
	h.reviewDir = ""
	st.SyncReview()
	if len(h.tree.Children(w1.ID)) != 0 {
		t.Error("the review node stayed after the review was closed")
	}
}

func TestOnlyOneReviewNodeIsKept(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	w := workerOf("L1", "w1", "docs", "working")
	w.Worktree = "/r"
	polled(h, lead("L1", "lead-one", "working"), w)
	st.SyncClaudeNodes(time.Now())
	wn := nodeWithKey(t, h, "worker:L1:w1")
	// Stale and copied review nodes under the same worker.
	_, _ = h.tree.AddAgentNode(wn.ID, "review old", tree.NodeReview, "review:/old")
	_, _ = h.tree.AddAgentNode(wn.ID, "review copy", tree.NodeReview, "review:/r")
	_, _ = h.tree.AddAgentNode(wn.ID, "review copy2", tree.NodeReview, "review:/r")
	h.reviewDir, h.reviewBranch = "/r", "b"
	st.SyncReview()
	st.SyncReview()
	reviews := 0
	for _, n := range h.tree.Children(wn.ID) {
		if n.Type == tree.NodeReview {
			reviews++
		}
	}
	if reviews != 1 {
		t.Errorf("%d review nodes under the worker, want 1", reviews)
	}
	// A review of another folder replaces it rather than adding to it.
	h.reviewDir = "/old"
	w.Worktree = "/old"
	h.entries = []AgentEntry{lead("L1", "lead-one", "working"), w}
	st.SyncReview()
	st.SyncReview()
	reviews = 0
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeReview {
			reviews++
		}
	}
	if reviews != 1 {
		t.Errorf("%d review nodes in the tree, want 1", reviews)
	}
}

func TestAReviewOfAnAgentsFolderNestsUnderTheAgentWhenNoWorkerHasIt(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	a := lead("A1", "agent-one", "idle")
	a.Worktree = "/work/a1"
	polled(h, a)
	st.SyncClaudeNodes(time.Now())
	h.reviewDir, h.reviewBranch = "/work/a1", "feature"
	st.SyncReview()
	agent := nodeWithKey(t, h, "claude:A1")
	if kids := h.tree.Children(agent.ID); len(kids) != 1 || kids[0].Type != tree.NodeReview {
		t.Errorf("children of the agent = %+v", kids)
	}
	// A review of a folder no agent works in has no place in the tree.
	h.reviewDir = "/somewhere/else"
	st.SyncReview()
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeReview {
			t.Errorf("a review with no agent got a node: %+v", n)
		}
	}
}

func TestAnAgentThatIsGoneIsRemovedButAKeptLinkEnds(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	kept := startedNode(t, h, tree.RootID, "arbor-fix", "sess-1", "arbor-fix", "idle")
	polled(h, lead("L1", "lead-one", "working"), workerOf("L1", "w1", "docs", "working"), lead("S2", "solo", "idle"))
	h.sessions = []claudecode.Session{{ID: "sess-1", State: claudecode.StateIdle}}
	st.SyncClaudeNodes(time.Now())
	under := startedNode(t, h, nodeWithKey(t, h, "claude:S2").ID, "arbor-under", "sess-2", "arbor-under", "idle")

	h.sessions = nil
	h.entries = nil // nothing is listed any more
	for i := 1; i <= 2; i++ {
		st.SyncClaudeNodes(time.Now())
		if kept.Status == tree.StatusKilled || len(h.tree.State().Nodes) != 6 {
			t.Fatalf("after %d missing polls: kept %s, %d nodes", i, kept.Status, len(h.tree.State().Nodes))
		}
	}
	st.SyncClaudeNodes(time.Now())
	if kept.Status != tree.StatusKilled || h.tree.Get(kept.ID) == nil {
		t.Errorf("the kept link = %s (present %v), want an ended link that stays", kept.Status, h.tree.Get(kept.ID) != nil)
	}
	for _, key := range []string{"claude:L1", "worker:L1:w1"} {
		for _, n := range h.tree.State().Nodes {
			if n.LiveKey == key {
				t.Errorf("the mirror %s stayed after its agent went", key)
			}
		}
	}
	solo := nodeWithKey(t, h, "claude:S2")
	if solo.Status != tree.StatusKilled || h.tree.Get(under.ID) == nil {
		t.Errorf("a link with a kept agent under it must stay (as ended), got %s", solo.Status)
	}
	// And it comes back to life when the agent is listed again.
	h.entries = []AgentEntry{lead("S2", "solo", "working")}
	st.SyncClaudeNodes(time.Now())
	if solo.Status != tree.StatusRunning || solo.ClaudeState != "working" {
		t.Errorf("the returned agent's node = %s/%s", solo.Status, solo.ClaudeState)
	}
}

// A session removed from the Agents view ends its node at once; a plain mirror
// then has nothing to keep it, but a link Arbor keeps stays until deleted.
func TestAnEndedMirrorGoesButAnEndedKeptLinkStays(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	kept := startedNode(t, h, tree.RootID, "arbor-fix", "sess-1", "arbor-fix", "idle")
	polled(h, lead("L1", "lead-one", "idle"))
	h.sessions = []claudecode.Session{{ID: "sess-1", State: claudecode.StateIdle}}
	st.SyncClaudeNodes(time.Now())
	mirror := nodeWithKey(t, h, "claude:L1")
	_ = h.tree.MarkClaudeRemoved(mirror.ID)
	_ = h.tree.MarkClaudeRemoved(kept.ID)
	h.entries = nil
	h.sessions = nil
	st.SyncClaudeNodes(time.Now())
	if h.tree.Get(mirror.ID) != nil {
		t.Error("an ended mirror stayed")
	}
	if h.tree.Get(kept.ID) == nil || kept.Status != tree.StatusKilled {
		t.Error("an ended link Arbor keeps was dropped before the user deleted it")
	}
}

func TestACursorOnAMirrorThatGoesMovesToItsParent(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, lead("L1", "lead-one", "working"))
	st.SyncClaudeNodes(time.Now())
	n := nodeWithKey(t, h, "claude:L1")
	h.cursor = n.ID
	h.entries = nil
	for i := 0; i < 3; i++ {
		st.SyncClaudeNodes(time.Now())
	}
	if h.cursor != tree.RootID || h.tree.Get(n.ID) != nil {
		t.Errorf("cursor %q, node present %v", h.cursor, h.tree.Get(n.ID) != nil)
	}
}

func TestATmuxAgentKeepsItsNodeWhenClaudeCodeListsIt(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, AgentEntry{Key: "tmux:fresh", Runtime: tree.RuntimeClaude, Name: "fresh", State: "", TmuxName: "fresh"})
	st.SyncClaudeNodes(time.Now())
	n := nodeWithKey(t, h, "tmux:fresh")
	h.entries = []AgentEntry{{Key: "claude:C9", Runtime: tree.RuntimeClaude, ID: "C9", Name: "fresh", State: "working", TmuxName: "fresh"}}
	st.SyncClaudeNodes(time.Now())
	if h.tree.Get(n.ID) != n || n.ClaudeID != "C9" || agentKey(n) != "claude:C9" || n.ClaudeState != "working" {
		t.Errorf("the node was replaced or not updated: %+v", n)
	}
	if len(h.tree.Children(tree.RootID)) != 1 {
		t.Errorf("the root has %d children, want 1", len(h.tree.Children(tree.RootID)))
	}
}

func TestOnlyTheLinkOfAnAgentReachesTheSessionFile(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	cx := AgentEntry{Key: "codex:cx", Runtime: tree.RuntimeCodex, ID: "cx", Name: "cx", State: "needs-you"}
	polled(h, lead("L1", "lead-one", "needs-you"), workerOf("L1", "w1", "docs", "needs-you"), cx)
	st.SyncClaudeNodes(time.Now())
	l := nodeWithKey(t, h, "claude:L1")
	l.Summary = "SCREEN TEXT THAT MUST NOT BE SAVED"
	startedNode(t, h, l.ID, "arbor-under", "sess-2", "arbor-under", "") // a kept agent under the lead: its link is kept
	h.reviewDir, h.reviewBranch = "/x", "b"
	w := workerOf("L1", "w1", "docs", "needs-you")
	w.Worktree = "/x"
	h.entries = []AgentEntry{lead("L1", "lead-one", "needs-you"), w, cx}
	st.SyncClaudeNodes(time.Now())

	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, h.tree.State()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, leak := range []string{"SCREEN TEXT", "needs-you", "worker:", "crew_worker", "agent_review", "docs", "cx"} {
		if strings.Contains(text, leak) {
			t.Errorf("session.json holds %q:\n%s", leak, text)
		}
	}
	var saved struct {
		Nodes map[string]map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	link := saved.Nodes[l.ID]
	if link["type"] != "agent_link" || link["claude_id"] != "L1" || link["claude_name"] != "lead-one" || link["agent_runtime"] != "claude" || link["status"] != "idle" {
		t.Errorf("the saved link = %v", link)
	}
	if _, ok := link["claude_state"]; ok {
		t.Error("the mirrored state was saved")
	}
	// The root, the lead's link (it has a kept agent under it) and that agent.
	// The Codex link, the worker and the review are mirrors of things that run
	// outside Arbor and are not kept.
	if len(saved.Nodes) != 3 {
		t.Errorf("%d nodes saved, want 3", len(saved.Nodes))
	}
}

// ---- which agent node is showing ----

func TestNodesAreLiveMirrorsOfTheAgentsState(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, lead("L1", "lead-one", "working"), workerOf("L1", "w1", "docs", "working"))
	st.SyncClaudeNodes(time.Now())
	l, w := nodeWithKey(t, h, "claude:L1"), nodeWithKey(t, h, "worker:L1:w1")
	if l.Status != tree.StatusRunning || l.ClaudeState != "working" || w.ClaudeState != "working" {
		t.Fatalf("lead %s/%s worker %s", l.Status, l.ClaudeState, w.ClaudeState)
	}

	h.entries = []AgentEntry{lead("L1", "lead-one", "needs-you"), workerOf("L1", "w1", "docs", "needs-you")}
	st.SyncClaudeNodes(time.Now())
	if l.Status != tree.StatusWaiting || l.ClaudeState != "needs-you" {
		t.Errorf("lead after needing you: %s/%s", l.Status, l.ClaudeState)
	}
	// A worker needing you is shown by its mark only: never as an Arbor
	// worker waiting for y/n, which the approval keys and Home would pick up.
	if w.ClaudeState != "needs-you" || w.Status == tree.StatusWaiting {
		t.Errorf("worker after blocking: %s/%s", w.Status, w.ClaudeState)
	}

	h.entries = []AgentEntry{lead("L1", "lead-one", "idle"), workerOf("L1", "w1", "docs", "done")}
	st.SyncClaudeNodes(time.Now())
	if l.Status != tree.StatusIdle || l.ClaudeState != "idle" || w.ClaudeState != "done" {
		t.Errorf("after finishing: lead %s/%s worker %s", l.Status, l.ClaudeState, w.ClaudeState)
	}
	// Only the links Arbor keeps are logged, by name.
	if len(h.events) != 0 {
		t.Errorf("found agents were logged: %v", h.events)
	}
}
