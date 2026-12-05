package tree

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// savedJSON saves the manager's state and returns the file's text.
func savedJSON(t *testing.T, m *Manager) (path, text string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "session.json")
	if err := Save(path, m.State()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, string(data)
}

// addStarted adds a link to a Claude agent Arbor started, as the agent actions do.
func addStarted(t *testing.T, m *Manager, parentID, name, id string) *Node {
	t.Helper()
	node, err := m.AddAgentNode(parentID, name, NodeAgent, "claude:"+id)
	if err != nil {
		t.Fatal(err)
	}
	node.ClaudeID, node.ClaudeName, node.ClaudeWorktree = id, name, name
	node.AgentRuntime, node.Kept = RuntimeClaude, true
	return node
}

// Only the link of an agent is saved: no state, no screen text.
func TestSessionJSONHoldsOnlyTheLinkOfAnAgent(t *testing.T) {
	m := NewManager("Root")
	node := addStarted(t, m, RootID, "arbor-x", "abcd1234")
	_ = m.SetClaudeState(node.ID, "needs-you", StatusWaiting)
	node.Summary = "SECRET SUMMARY"
	_, text := savedJSON(t, m)

	var decoded struct {
		Nodes map[string]map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(text), &decoded); err != nil {
		t.Fatal(err)
	}
	got := decoded.Nodes[node.ID]
	want := map[string]any{
		"id": node.ID, "parent_id": RootID, "title": "arbor-x", "type": "agent_link", "status": "idle",
		"children_ids": []any{},
		"claude_id":    "abcd1234", "claude_name": "arbor-x", "claude_worktree": "arbor-x",
		"agent_runtime": "claude", "kept": true,
	}
	for key, w := range want {
		if g, ok := got[key]; !ok || !sameJSON(g, w) {
			t.Errorf("saved %q = %v, want %v", key, g, w)
		}
	}
	for key := range got {
		if _, ok := want[key]; !ok {
			t.Errorf("the saved link carries an extra field %q", key)
		}
	}
	if strings.Contains(text, "SECRET") || strings.Contains(text, "needs-you") {
		t.Errorf("state or text leaked into session.json:\n%s", text)
	}
}

func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// Crew workers and reviews are live mirrors: never saved, and a plain mirror
// of an agent Arbor only found goes with its agent.
func TestLiveNodesAreNotSaved(t *testing.T) {
	m := NewManager("Root")
	lead, _ := m.AddAgentNode(RootID, "lead", NodeAgent, "claude:aaaa")
	lead.ClaudeID, lead.AgentRuntime = "aaaa", RuntimeClaude
	worker, _ := m.AddAgentNode(lead.ID, "worker", NodeCrewWorker, "worker:aaaa:w1")
	review, _ := m.AddAgentNode(worker.ID, "review", NodeReview, "review:/x")
	m.State().ActiveNodeID = review.ID
	path, text := savedJSON(t, m)
	for _, name := range []string{"lead", "worker", "review", "crew_worker", "agent_review", "aaaa"} {
		if strings.Contains(text, name) {
			t.Errorf("a mirror reached session.json (%q):\n%s", name, text)
		}
	}
	// The unsaved active node falls back to something that exists.
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Nodes[loaded.ActiveNodeID] == nil {
		t.Errorf("active node %q is not in the saved tree", loaded.ActiveNodeID)
	}
}

// A mirror that has a kept agent under it is saved, so the tree keeps its
// shape after a restart.
func TestLinkWithAnAgentUnderItIsSaved(t *testing.T) {
	m := NewManager("Root")
	link, _ := m.AddAgentNode(RootID, "agent", NodeAgent, "codex:fix")
	link.ClaudeID, link.AgentRuntime = "fix", RuntimeCodex
	addStarted(t, m, link.ID, "child", "c1")
	path, _ := savedJSON(t, m)
	state, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got := state.Nodes[link.ID]
	if got == nil || got.AgentRuntime != RuntimeCodex || got.ClaudeID != "fix" || len(got.ChildrenIDs) != 1 {
		t.Errorf("the link with an agent under it was not saved: %+v", got)
	}
}

// What is kept under a node that is not saved moves up to the nearest saved
// ancestor instead of being lost.
func TestSavedChildrenOfADroppedNodeMoveUpToTheNearestSavedAncestor(t *testing.T) {
	m := NewManager("Root")
	lead, _ := m.AddAgentNode(RootID, "lead", NodeAgent, "claude:aaaa")
	lead.ClaudeID, lead.AgentRuntime, lead.Kept = "aaaa", RuntimeClaude, true
	worker, _ := m.AddAgentNode(lead.ID, "worker", NodeCrewWorker, "worker:aaaa:w1")
	started := addStarted(t, m, worker.ID, "arbor-x", "bbbb")
	unlisted, _ := m.AddAgentNode(RootID, "fresh", NodeAgent, "tmux:fresh") // no session id yet
	under := addStarted(t, m, unlisted.ID, "under", "cccc")

	path, _ := savedJSON(t, m)
	state, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := state.Nodes[started.ID]; got == nil || got.ParentID != lead.ID {
		t.Fatalf("the started link = %+v, want it under the lead", got)
	}
	if kids := state.Nodes[lead.ID].ChildrenIDs; len(kids) != 1 || kids[0] != started.ID {
		t.Errorf("the lead's children = %v", kids)
	}
	if got := state.Nodes[under.ID]; got == nil || got.ParentID != RootID {
		t.Errorf("the link under an unlisted agent = %+v, want it under the root", got)
	}
	if state.Nodes[worker.ID] != nil || state.Nodes[unlisted.ID] != nil {
		t.Error("a node that is not saved was saved")
	}
	for id, n := range state.Nodes {
		if n.ParentID != "" && state.Nodes[n.ParentID] == nil {
			t.Errorf("%s has the missing parent %s", id, n.ParentID)
		}
	}
	if len(m.Get(worker.ID).ChildrenIDs) != 1 || started.ParentID != worker.ID {
		t.Error("saving changed the live tree")
	}
}

func TestRemoveNodeOnlyRemovesAgentLinksWithNothingUnderThem(t *testing.T) {
	m := NewManager("Root")
	link, _ := m.AddAgentNode(RootID, "agent", NodeAgent, "claude:x")
	busy, _ := m.AddAgentNode(RootID, "busy", NodeAgent, "claude:y")
	_, _ = m.AddAgentNode(busy.ID, "child", NodeAgent, "claude:z")
	if err := m.RemoveNode(RootID); err == nil {
		t.Error("the root was removed")
	}
	if err := m.RemoveNode(busy.ID); err == nil {
		t.Error("a link with an agent under it was removed")
	}
	m.State().ActiveNodeID = link.ID
	if err := m.RemoveNode(link.ID); err != nil {
		t.Fatal(err)
	}
	if m.Get(link.ID) != nil || m.State().ActiveNodeID != RootID {
		t.Errorf("link still there or active node not moved to its parent: %q", m.State().ActiveNodeID)
	}
	next, _ := m.AddAgentNode(RootID, "next", NodeAgent, "claude:n")
	if m.Get(next.ID) != next || next.ID == busy.ID {
		t.Errorf("the next node got a clashing ID %q", next.ID)
	}
}

func TestEndedLinkComesBack(t *testing.T) {
	m := NewManager("Root")
	link, _ := m.AddAgentNode(RootID, "agent", NodeAgent, "codex:x")
	_ = m.MarkClaudeRemoved(link.ID)
	if link.Status != StatusKilled {
		t.Fatal("not ended")
	}
	if err := m.ReviveAgent(link.ID); err != nil || link.Status != StatusIdle {
		t.Errorf("revive = %v, status %s", err, link.Status)
	}
}
