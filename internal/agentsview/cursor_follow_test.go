package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// A pause (p), :restart and :close stop an agent's session, so its row comes
// back under another key (a paused row, a starting row, its new session).
// The cursor follows that agent, and only it: not another agent, and not
// after the owner moved the cursor elsewhere.
func TestTheCursorFollowsTheSameAgentToItsNewRow(t *testing.T) {
	s, h, _, _ := newState(t)
	pid := s.host.Project().ID
	s.agents.Started = map[string]StartedAgent{
		"ag1":   {At: time.Now(), ProjectID: pid},
		"other": {At: time.Now(), ProjectID: pid},
	}
	s.PointAgentsAt("tmux:ag1")
	if row, ok := s.CursorRow(); !ok || row.Key != "tmux:ag1" {
		t.Fatalf("cursor on %q (%v)", row.Key, ok)
	}

	// Paused: its starting row is gone, its record's row stands for it.
	delete(s.agents.Started, "ag1")
	n, err := h.tree.AddAgentNode(tree.RootID, "ag1", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Process.TmuxSession, n.Paused = "ag1", true
	row, ok := s.CursorRow()
	if !ok || row.Key != NodeRowKey(pid, n.ID) {
		t.Fatalf("after the pause the cursor is on %q (%v), want its paused row", row.Key, ok)
	}

	// Started again under its name: the cursor follows once more.
	n.Paused = false
	s.agents.Started["ag1"] = StartedAgent{At: time.Now(), ProjectID: pid}
	if row, ok := s.CursorRow(); !ok || row.Key != "tmux:ag1" {
		t.Fatalf("after the start the cursor is on %q (%v)", row.Key, ok)
	}

	// Gone with no row of its own: nothing is selected (never another agent).
	delete(s.agents.Started, "ag1")
	if row, ok := s.CursorRow(); ok {
		t.Fatalf("the cursor slid to %q", row.Key)
	}
}

// Names repeat: an old record stopped by a restart keeps the tmux name it ran
// under. When the agent under the cursor is paused, the cursor goes to that
// agent's own row, never to the old record that shares its name; with no
// record to tell them apart and two rows of the name, it goes nowhere.
func TestTheCursorNeverFollowsToAnotherRecordWithTheSameName(t *testing.T) {
	s, h, _, _ := newState(t)
	pid := s.host.Project().ID
	old, err := h.tree.AddAgentNode(tree.RootID, "ag1 (old)", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	old.Process.TmuxSession, old.StoppedByRestart = "ag1", true // listed first
	cur, err := h.tree.AddAgentNode(tree.RootID, "ag1", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	cur.Process.TmuxSession, cur.LiveKey, cur.ClaudeID = "ag1", "tmux:ag1", "tmux:ag1"
	s.agents.Started = map[string]StartedAgent{"ag1": {At: time.Now(), ProjectID: pid}}
	s.PointAgentsAt("tmux:ag1")
	if row, ok := s.CursorRow(); !ok || row.Key != "tmux:ag1" {
		t.Fatalf("cursor on %q (%v)", row.Key, ok)
	}

	// Paused: two rows now carry the name ag1, the old record's first.
	delete(s.agents.Started, "ag1")
	cur.Paused, cur.LiveKey = true, ""
	row, ok := s.CursorRow()
	if !ok || row.Key != NodeRowKey(pid, cur.ID) {
		t.Fatalf("after the pause the cursor is on %q (%v), want %q, not the old record %q",
			row.Key, ok, NodeRowKey(pid, cur.ID), NodeRowKey(pid, old.ID))
	}

	// An agent with no record: two rows of its name, so no guess.
	s.agents.Started["ag2"] = StartedAgent{At: time.Now(), ProjectID: pid}
	s.PointAgentsAt("tmux:ag2")
	if row, ok := s.CursorRow(); !ok || row.Key != "tmux:ag2" {
		t.Fatalf("cursor on %q (%v)", row.Key, ok)
	}
	delete(s.agents.Started, "ag2")
	for _, title := range []string{"ag2 a", "ag2 b"} {
		n, err := h.tree.AddAgentNode(tree.RootID, title, tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.Process.TmuxSession, n.StoppedByRestart = "ag2", true
	}
	if row, ok := s.CursorRow(); ok {
		t.Fatalf("with two rows named ag2 the cursor went to %q", row.Key)
	}
}
