package tree

import (
	"path/filepath"
	"testing"
)

// claudeUnderParent builds root -> parent agent -> Claude agent.
func claudeUnderParent(t *testing.T) (m *Manager, parent, claude *Node) {
	t.Helper()
	m = NewManager("Root")
	parent = addStarted(t, m, RootID, "parent", "pppp0000")
	claude = addStarted(t, m, parent.ID, "arbor-x", "abcd1234")
	return m, parent, claude
}

func TestClaudeStateIsNeverFinalUntilRemoved(t *testing.T) {
	m, _, claude := claudeUnderParent(t)
	for _, status := range []NodeStatus{StatusFolded, StatusCompleted, StatusKilled} {
		if err := m.SetClaudeState(claude.ID, "done", status); err == nil {
			t.Errorf("SetClaudeState accepted the final status %s", status)
		}
	}
	// Done / idle are shown with an Idle status, and the session can go on.
	if err := m.SetClaudeState(claude.ID, "done", StatusIdle); err != nil {
		t.Fatal(err)
	}
	if err := m.SetClaudeState(claude.ID, "working", StatusRunning); err != nil {
		t.Errorf("a done session could not go back to working: %v", err)
	}
	if err := m.MarkClaudeRemoved(claude.ID); err != nil {
		t.Fatal(err)
	}
	if claude.Status != StatusKilled {
		t.Errorf("status = %s, want killed", claude.Status)
	}
	if err := m.SetClaudeState(claude.ID, "working", StatusRunning); err == nil {
		t.Error("a removed session came back to life")
	}
}

func TestReloadDoesNotKeepARunningStateOfAnAgent(t *testing.T) {
	m, _, claude := claudeUnderParent(t)
	_ = m.SetClaudeState(claude.ID, "working", StatusRunning)
	path := filepath.Join(t.TempDir(), "session.json")
	if err := Save(path, m.State()); err != nil {
		t.Fatal(err)
	}
	state, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := state.Nodes[claude.ID]; got.Status != StatusIdle || got.ClaudeState != "" {
		t.Errorf("running session came back as %s/%s", got.Status, got.ClaudeState)
	}
}
