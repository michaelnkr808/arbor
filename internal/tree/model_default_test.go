package tree

import (
	"path/filepath"
	"testing"
)

func TestWhereTheModelCameFromRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	m := NewManager("root")
	n, err := m.AddAgentNode(RootID, "lit", NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.ModelFrom, n.ModelSeen = "c1", true, ModelDefault, "seen"
	if err := Save(path, m.State()); err != nil {
		t.Fatal(err)
	}
	if loaded, err := Load(path); err != nil || loaded.Nodes[n.ID] == nil || loaded.Nodes[n.ID].ModelFrom != ModelDefault || loaded.Nodes[n.ID].ModelSeen != "seen" {
		t.Fatalf("loaded %+v %v", loaded, err)
	}
}
