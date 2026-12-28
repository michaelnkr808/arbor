package tree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAChosenSkipIsAMarkOfItsOwnBesideTheOldSkip(t *testing.T) {
	for _, chosen := range []bool{true, false} {
		m := NewManager("p")
		n, err := m.AddAgentNode(RootID, "keen", NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.Kept, n.Process.TmuxSession = "term-a", true, "keen"
		n.SkipPermissions, n.SkipChosen = true, chosen
		path := filepath.Join(t.TempDir(), "session.json")
		if err := Save(path, m.State()); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "\"skip_permissions\": true") || strings.Contains(string(data), "skip_chosen") != chosen {
			t.Errorf("chosen %v is saved as %s", chosen, data)
		}
		state, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := state.Nodes[n.ID]; !got.SkipPermissions || got.SkipChosen != chosen {
			t.Errorf("chosen %v loads as skip %v, chosen %v", chosen, got.SkipPermissions, got.SkipChosen)
		}
	}
}
