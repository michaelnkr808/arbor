package tree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// asked_name is saved with an agent link and read back; a file without it
// (an older build's) loads with none.
func TestAskedNameRoundTrip(t *testing.T) {
	m := NewManager("root")
	n, err := m.AddAgentNode(RootID, "arb-97", NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AskedName = "c1", true, "arb-97"
	n.Process.TmuxSession = "arb-97"
	path := filepath.Join(t.TempDir(), "session.json")
	if err := Save(path, m.State()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"asked_name": "arb-97"`) {
		t.Fatalf("saved file lacks asked_name (%v):\n%s", err, data)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Nodes[n.ID]; got == nil || got.AskedName != "arb-97" {
		t.Fatalf("loaded %+v", got)
	}
	old := strings.Replace(string(data), `"asked_name": "arb-97",`, "", 1)
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if loaded, err = Load(path); err != nil || loaded.Nodes[n.ID] == nil || loaded.Nodes[n.ID].AskedName != "" {
		t.Fatalf("a file without asked_name: %v %+v", err, loaded)
	}
}
