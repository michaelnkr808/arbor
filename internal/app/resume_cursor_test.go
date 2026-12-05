package app

import (
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

// Regression: after w resumed a paused worktree agent,
// no row was marked. The cursor stays on the agent through the whole resume:
// on its starting row once w is done, and on its new conversation's row once
// the poll lists it. (The follow; this is the flow as hit.)
func TestWResumeKeepsTheCursorOnTheAgent(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	n := s.child
	n.Paused, n.ResumeID = true, "sess-child"
	parent := finished("pppp1111", "parent", s.parent.WorktreePath)
	s.listing(parent) // paused: its session is no longer listed
	pollAndLook(t, s.claudeEnv)
	restoreWorld(t, s.m, map[string]string{"sess-child": s.cwt})
	s.m.agents.SetCursorKey(agentsview.NodeRowKey(s.a.ID, n.ID))
	if row, ok := s.m.agents.CursorRow(); !ok || row.NodeID != n.ID {
		t.Fatalf("the cursor is not on the paused child: %v", rowNames(s.m))
	}
	s.m.View()
	s.key("w")
	if n.Paused {
		t.Fatalf("not resumed: %q", s.m.notice)
	}
	if row, ok := s.m.agents.CursorRow(); !ok || row.TmuxName != "child-tmux" {
		t.Errorf("after w the cursor is on %q (%v), want the child's starting row: %v", row.Key, ok, rowNames(s.m))
	}
	// tmux shows the agent where the resume said it started it: pane %91,
	// process 9001 (the pane's own process, as respawn-pane leaves it).
	s.setSessions(append(s.exist, "child-tmux")...)
	s.procs[9001] = 1
	panes := []string{"9001\tchild-tmux\t%91"}
	if data, err := os.ReadFile(s.panes); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			if l != "" {
				panes = append(panes, l)
			}
		}
	}
	s.setPanes(panes...)
	resumed := interactive("cccc3333", "child-tmux", s.cwt, 9001, "idle", "idle")
	resumed.SessionID = "sess-child" // w continued its own conversation
	s.listing(parent, resumed)
	pollAndLook(t, s.claudeEnv)
	s.m.View()
	if row, ok := s.m.agents.CursorRow(); !ok || row.Key != "claude:cccc3333" {
		t.Errorf("once listed the cursor is on %q (%v), want the child's new row: %v", row.Key, ok, rowNames(s.m))
	}
}
