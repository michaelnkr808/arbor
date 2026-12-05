package tree

import "testing"

// The identity an agent started with survives save and load; an old node has none.
func TestAgentRoleIsSavedAndLoaded(t *testing.T) {
	m := NewManager("Root")
	n, err := m.AddAgentNode(RootID, "keen-cedar", NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	old, err := m.AddAgentNode(RootID, "old-one", NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.Process.TmuxSession = "term-a", true, "keen-cedar"
	old.ClaudeID, old.Kept, old.Process.TmuxSession = "term-b", true, "old-one"
	n.AgentRole, n.AgentEffort, n.AgentPermission = "Lead", "high", "plan"
	state := saveAndLoad(t, m)
	got := state.Nodes[n.ID]
	if got.AgentRole != "Lead" || got.AgentEffort != "high" || got.AgentPermission != "plan" {
		t.Errorf("loaded %+v", got)
	}
	if o := state.Nodes[old.ID]; o.AgentRole != "" || o.AgentEffort != "" || o.AgentPermission != "" {
		t.Errorf("old node loaded %+v", o)
	}
}
