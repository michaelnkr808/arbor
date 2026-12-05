package tree

import "testing"

// What a restore after a restart needs is saved with an agent's link and comes
// back on load.
func TestRestoreFactsSurviveSaveAndLoad(t *testing.T) {
	m := NewManager("Root")
	n, err := m.AddAgentNode(RootID, "keen-cedar", NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "term-a", true, "keen-cedar", "%2", 6316
	n.ResumeID, n.Process.ClaudeStart, n.ClaudeCwd = "conv-a", "Sat Nov 14 10:00:00 2026", "/p/repo"
	n.AgentModel, n.SkipPermissions, n.EndedByYou, n.StoppedByRestart = "opus", true, true, true
	got := saveAndLoad(t, m).Nodes[n.ID]
	if got.ResumeID != "conv-a" || got.Process.ClaudeStart != n.Process.ClaudeStart || got.ClaudeCwd != "/p/repo" || got.AgentModel != "opus" ||
		!got.SkipPermissions || !got.EndedByYou || !got.StoppedByRestart || got.Status != StatusIdle {
		t.Errorf("loaded %+v", got)
	}
}
