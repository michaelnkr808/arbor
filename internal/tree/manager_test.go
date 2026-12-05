package tree

import "testing"

func TestAddAgentNodeDottedIDs(t *testing.T) {
	m := NewManager("Goal")
	a, _ := m.AddAgentNode("1", "a", NodeAgent, "")
	b, _ := m.AddAgentNode("1", "b", NodeAgent, "")
	c, _ := m.AddAgentNode(b.ID, "c", NodeCrewWorker, "")
	if a.ID != "1.1" || b.ID != "1.2" || c.ID != "1.2.1" {
		t.Fatalf("got IDs %s %s %s", a.ID, b.ID, c.ID)
	}
	if c.ParentID != "1.2" || len(m.Children("1")) != 2 {
		t.Fatal("parent/child links wrong")
	}
	if _, err := m.AddAgentNode("9", "x", NodeAgent, ""); err == nil {
		t.Fatal("expected error for missing parent")
	}
	if _, err := m.AddAgentNode("1", "x", NodeRoot, ""); err == nil {
		t.Fatal("a node that is not an agent was added")
	}
}

func TestAddAgentNodeNeverOverwritesAnExistingID(t *testing.T) {
	m := NewManager("Goal")
	// Plant a node whose ID collides with the next generated one (what a gap
	// left by a removed node looks like).
	m.state.Nodes["1.1"] = &Node{ID: "1.1"}
	node, err := m.AddAgentNode("1", "x", NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	if node.ID != "1.2" {
		t.Errorf("new node got %q, want the next free ID 1.2", node.ID)
	}
	if m.state.Nodes["1.1"].Title != "" {
		t.Fatal("existing node was overwritten")
	}
}

// TestAddRecordCopyKeepsTheRecordInANewPlace: a record moved to another
// project's tree keeps every field but its place (app moveRecord).
func TestAddRecordCopyKeepsTheRecordInANewPlace(t *testing.T) {
	src := NewManager("A")
	par, _ := src.AddAgentNode(RootID, "par", NodeAgent, "")
	n, _ := src.AddAgentNode(par.ID, "kid", NodeAgent, "claude:k")
	n.ClaudeID, n.ResumeID, n.Process.TmuxSession, n.Process.TmuxPID, n.Process.AgentStart, n.ParentAgentID = "k", "conv", "kid", 300, "S300", par.ID
	dst := NewManager("B")
	_, _ = dst.AddAgentNode(RootID, "other", NodeAgent, "")
	moved, err := dst.AddRecordCopy(n)
	if err != nil {
		t.Fatal(err)
	}
	if moved.ID == n.ID || moved.ID != "1.2" || moved.ParentID != RootID || moved.ChildrenIDs != nil || moved.ParentAgentID != "" {
		t.Fatalf("place: id %q parent %q children %v parent agent %q", moved.ID, moved.ParentID, moved.ChildrenIDs, moved.ParentAgentID)
	}
	if moved.ClaudeID != "k" || moved.ResumeID != "conv" || moved.Process.TmuxSession != "kid" || moved.Process.TmuxPID != 300 || moved.Process.AgentStart != "S300" || moved.LiveKey != "claude:k" || moved.Title != "kid" {
		t.Fatalf("the record changed: %+v", moved)
	}
	if dst.Get(moved.ID) != moved || len(dst.Children(RootID)) != 2 {
		t.Fatal("the copy is not under the root")
	}
}
