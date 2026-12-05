package tree

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// saveAndLoad saves m to a temp file and loads it back.
func saveAndLoad(t *testing.T, m *Manager) *TreeState {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "session.json")
	if err := Save(path, m.State()); err != nil {
		t.Fatal(err)
	}
	state, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "missing.json"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
}

func TestLoadRejectsBadFiles(t *testing.T) {
	cases := map[string]string{
		"not json":   `{`,
		"no root":    `{"root_id":"1","active_node_id":"1","nodes":{}}`,
		"null node":  `{"root_id":"1","active_node_id":"1","nodes":{"1":{"id":"1"},"1.1":null}}`,
		"null nodes": `{"root_id":"1","active_node_id":"1","nodes":null}`,
	}
	for name, content := range cases {
		path := filepath.Join(t.TempDir(), "session.json")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// An agent record keeps the process identity the tracking rule binds by
// (its pane process's start, its claude, the tmux server, when it was
// written) across a save and a load: quitting and reopening Arbor loses none
// of it.
func TestAnAgentsProcessIdentityIsSaved(t *testing.T) {
	m := NewManager("root")
	n, err := m.AddAgentNode(m.State().RootID, "fa", NodeAgent, "claude:term-conv")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime = "term-conv", true, RuntimeClaude
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "fa", "%3", 300
	n.Process.ProcServer, n.Process.PaneStart, n.Process.AgentPID, n.Process.AgentStart, n.Process.ProcAt, n.Process.ProcUnknown = "srv1", "S300", 300, "S300", 1764000000000, true
	got := saveAndLoad(t, m).Nodes[n.ID]
	if got == nil || got.Process.ProcServer != "srv1" || got.Process.PaneStart != "S300" || got.Process.AgentPID != 300 || got.Process.AgentStart != "S300" ||
		got.Process.ProcAt != 1764000000000 || !got.Process.ProcUnknown {
		t.Errorf("after a save and a load: %+v", got)
	}
}
