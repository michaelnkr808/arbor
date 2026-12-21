package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAClaudeCodeWorktreeStartIsStillKnownByItsTmuxKey(t *testing.T) {
	e := newDeskEnv(t)
	canStart(e.m)
	wt := filepath.Join(e.ws.Home(), "worktrees", e.a.ID, "wt-claude")
	e.m.Update(agentsview.AgentStartedMsg{Name: "wt-claude", Requested: "wt-claude", Runtime: tree.RuntimeClaude, ProjectID: e.a.ID,
		Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/wt-claude", Base: "main", Title: "branch: wt-claude", Pane: "%1"}})
	n := agentNamed(e.m.tree, "wt-claude")
	if n == nil || n.LiveKey != "tmux:wt-claude" || n.ClaudeID != "tmux:wt-claude" {
		t.Fatalf("the Claude Code record: %+v", n)
	}
}

// An agent of any program but Claude Code started in a new worktree keeps
// its one record for as long as its pane runs it, and the record still ends,
// with its line, once the pane no longer does.
func TestAnotherProgramStartedInAWorktreeKeepsItsRecordWhileItRuns(t *testing.T) {
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		t.Run(k.Runtime, func(t *testing.T) {
			e := newDeskEnv(t)
			m := e.m
			canStart(m)
			name := "wt-" + k.Runtime
			wt := filepath.Join(e.ws.Home(), "worktrees", e.a.ID, name)
			if err := os.MkdirAll(wt, 0o755); err != nil {
				t.Fatal(err)
			}
			m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: k.Runtime, ProjectID: e.a.ID,
				Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Pane: "%1"}})
			m.agents.Inner().Polling = false
			e.setSessions(name)
			e.setPanes(name + "\t%1\t" + k.Process() + "\t" + wt + "\t1700000000\t/usr/bin/env " + k.Program)
			setCapture(t, idleScreen)
			e.listing()
			gone := func() []string { return logLines(t, e.ws, "its process is gone, so its record in Arbor ended") }
			for i := 0; i < agentsview.MissesToRemove+3; i++ {
				pollOn(t, m)
			}
			var records []*tree.Node
			for _, n := range onDisk(t, e.ws, e.a).State().Nodes {
				if n.Type == tree.NodeAgent && (n.Process.TmuxSession == name || n.ClaudeID == name) {
					records = append(records, n)
				}
			}
			if len(records) != 1 || records[0].Status == tree.StatusKilled || records[0].WorktreePath != wt {
				for _, n := range records {
					t.Logf("record %s: status %s, worktree %q, session %q, id %q", n.ID, n.Status, n.WorktreePath, n.Process.TmuxSession, n.ClaudeID)
				}
				t.Fatalf("%s has %d records while its pane runs it, want one running record in its worktree", name, len(records))
			}
			if got := tracking.RecordKey(records[0]); got != k.RowKey(name) {
				t.Errorf("the record is known by %q, its row by %q", got, k.RowKey(name))
			}
			if lines := gone(); len(lines) != 0 {
				t.Fatalf("ended while its pane runs it: %v", lines)
			}

			e.setPanes()
			e.setSessions()
			for i := 0; i < agentsview.MissesToRemove+1; i++ {
				pollOn(t, m)
			}
			n := agentNamed(onDisk(t, e.ws, e.a), name)
			if n == nil || n.Status != tree.StatusKilled {
				t.Fatalf("its pane is gone and its record still runs: %+v", n)
			}
			if lines := gone(); len(lines) != 1 {
				t.Errorf("the ended line, once: %v", lines)
			}
		})
	}
}
