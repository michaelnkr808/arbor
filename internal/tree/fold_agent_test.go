package tree

import "testing"

// A folded agent branch is saved as a folded line with its summary, and the
// tmux record of a live agent branch survives a save and load.
func TestFoldedAgentBranchAndTmuxRecordSurviveASave(t *testing.T) {
	m := NewManager("Root")
	parent, _ := m.AddAgentNode(RootID, "parent", NodeAgent, "")
	parent.ClaudeID, parent.Kept = "P1", true
	live, _ := m.AddAgentNode(parent.ID, "live", NodeAgent, "")
	live.ClaudeID, live.Kept, live.BranchKind = "L1", true, BranchAgent
	live.WorktreePath, live.WorktreeBranch = "/h/worktrees/p1/live", "arbor/live"
	live.Process.TmuxSession, live.Process.TmuxPane, live.Process.TmuxPID, live.MergedNote = "live", "%3", 77, "merged b"
	done, _ := m.AddAgentNode(parent.ID, "done", NodeAgent, "")
	done.ClaudeID, done.Kept, done.BranchKind = "D1", true, BranchAgent
	done.WorktreePath, done.WorktreeBranch = "/h/worktrees/p1/done", "arbor/done"
	if err := m.FoldAgent(done.ID, "it added b"); err != nil {
		t.Fatal(err)
	}
	if err := m.FoldAgent(done.ID, "again"); err == nil {
		t.Error("folded twice")
	}
	if err := m.FoldAgent(parent.ID, "x"); err == nil {
		t.Error("folded an agent without a worktree")
	}
	back := saveAndLoad(t, m)
	d, l := back.Nodes[done.ID], back.Nodes[live.ID]
	if d.Status != StatusFolded || d.Summary != "it added b" || d.WorktreePath != "" || d.WorktreeBranch != "arbor/done" {
		t.Errorf("folded = %+v", d)
	}
	info, ok := l.BranchInfo()
	if !ok || info.Session != "live" || info.Pane != "%3" || info.PID != 77 || l.Status != StatusIdle || l.MergedNote != "merged b" {
		t.Errorf("live = %+v", info)
	}
}
