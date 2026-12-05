package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// The case "misfiled record" of docs/reference/agent-tracking.md: a record an older build filed in
// the open project for another project's agent stayed there for good (it is
// neither ended nor doubled, TestAMisfiledRecordIsNotEndedNorDoubled), so that
// project's keys and :restart acted on it from the wrong tree. The polls move
// it to the project its start names, whole, and leave no live copy behind.
func TestAMisfiledRecordMovesToItsProject(t *testing.T) {
	e := newDeskEnv(t)
	m := e.m
	canStart(m)
	wt := filepath.Join(e.ws.Home(), "worktrees", e.b.ID, "q4")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	savedTree(t, e.ws, e.a, func(tm *tree.Manager) {
		n, _ := tm.AddAgentNode(tree.RootID, "q4", tree.NodeAgent, "tmux:q4")
		n.ClaudeID, n.Kept, n.AgentRuntime = "tmux:q4", true, tree.RuntimeClaude
		n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "q4", "%60010", 70001
		n.WorktreePath, n.WorktreeBranch, n.BaseBranch = wt, "arbor/q4", "main"
		n.AgentModel = "opus"
		n.ResumeID = "conv-q4"  // the conversation the old build's polls saw it in
		n.ParentAgentID = "1.9" // a link into this project's tree, which the move must not carry
	})
	m.agents.Inner().Started["q4"] = agentsview.StartedAgent{At: time.Now(), ProjectID: e.b.ID, Pane: "%60010", PID: 70001,
		Program: tmuxdesk.ProgramClaude, Dir: wt, Model: "opus"}
	e.listing(fakeSession{ID: "q4000001", Name: "q4", Cwd: wt, State: "done", Status: "idle", SessionID: "conv-q4"})
	for i := 0; i < agentsview.MissesToRemove+1; i++ {
		pollOn(t, m)
	}
	moved := agentNamed(onDisk(t, e.ws, e.b), "q4")
	if moved == nil || moved.Status == tree.StatusKilled || moved.WorktreePath != wt || moved.Process.TmuxSession != "q4" || moved.AgentModel != "opus" {
		t.Errorf("the record is not in %s, whole: %+v", e.b.Name, moved)
	}
	if moved != nil && moved.ParentAgentID != "" {
		t.Errorf("the moved record keeps a link into %s's tree: %q", e.a.Name, moved.ParentAgentID)
	}
	if n := agentNamed(onDisk(t, e.ws, e.a), "q4"); n != nil && n.Status != tree.StatusKilled {
		t.Errorf("a live copy stays in %s: %+v", e.a.Name, n)
	}
}
