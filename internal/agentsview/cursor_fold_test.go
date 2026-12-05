package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// Regression: after u then y the cursor mark was gone (no row marked,
// and the next row key said "Move onto an agent first"). The folded child has
// no row any more; the cursor goes to the parent it was folded into.
func TestTheCursorGoesToTheParentAfterAFold(t *testing.T) {
	s, h, _, _ := newState(t)
	pid := s.host.Project().ID
	s.agents.Started = map[string]StartedAgent{
		"par": {At: time.Now(), ProjectID: pid},
		"ch":  {At: time.Now(), ProjectID: pid},
	}
	par, err := h.tree.AddAgentNode(tree.RootID, "par", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	par.Process.TmuxSession, par.LiveKey, par.ClaudeID = "par", "tmux:par", "tmux:par"
	ch, err := h.tree.AddAgentNode(par.ID, "ch", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	ch.Process.TmuxSession, ch.LiveKey, ch.ClaudeID, ch.ParentAgentID = "ch", "tmux:ch", "tmux:ch", par.ID
	ch.WorktreePath, ch.WorktreeBranch, ch.BaseBranch, ch.BranchKind = t.TempDir(), "arbor/ch", "arbor/par", tree.BranchAgent
	s.PointAgentsAt("tmux:ch")
	if row, ok := s.CursorRow(); !ok || row.Key != "tmux:ch" {
		t.Fatalf("cursor on %q (%v)", row.Key, ok)
	}

	// The fold: the child's process is stopped and its record folded.
	delete(s.agents.Started, "ch")
	if err := h.tree.FoldAgent(ch.ID, "done"); err != nil {
		t.Fatal(err)
	}
	ch.EndedByYou = true
	row, ok := s.CursorRow()
	if !ok || row.Key != "tmux:par" {
		t.Fatalf("after the fold the cursor is on %q (%v), want the parent's row", row.Key, ok)
	}
}
