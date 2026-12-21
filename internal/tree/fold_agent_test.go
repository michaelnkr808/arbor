package tree

import "testing"

func TestFoldAgentClearsTheStoppedByRestartMark(t *testing.T) {
	m := NewManager("Root")
	n, _ := m.AddAgentNode(RootID, "done", NodeAgent, "")
	n.ClaudeID, n.Kept, n.BranchKind = "D1", true, BranchAgent
	n.WorktreePath, n.StoppedByRestart = "/h/worktrees/p1/done", true
	if err := m.FoldAgent(n.ID, "it added b"); err != nil {
		t.Fatal(err)
	}
	if n.StoppedByRestart {
		t.Error("a folded agent is still stopped by a restart")
	}
}

func TestAFoldedRecordSavedStoppedByARestartDoesNotAwaitOne(t *testing.T) {
	m := NewManager("Root")
	old, _ := m.AddAgentNode(RootID, "old", NodeAgent, "")
	old.ClaudeID, old.Kept, old.Status, old.StoppedByRestart = "O1", true, StatusFolded, true
	live, _ := m.AddAgentNode(RootID, "live", NodeAgent, "")
	live.ClaudeID, live.Kept, live.StoppedByRestart = "L1", true, true
	back := saveAndLoad(t, m)
	if o := back.Nodes[old.ID]; o.Status != StatusFolded || !o.StoppedByRestart || o.AwaitsRestore() {
		t.Errorf("folded record %+v awaits %v", o, o.AwaitsRestore())
	}
	if !back.Nodes[live.ID].AwaitsRestore() {
		t.Error("a stopped record that is not folded does not await a restore")
	}
}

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
