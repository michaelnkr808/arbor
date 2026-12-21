package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// When the agent under the cursor ends, its record goes to the
// folded Recent group and its row goes. No row showed the cursor mark until a
// key was pressed. The cursor follows the agent there: onto Recent's heading
// while the group is folded, onto the agent's record once it is open. Never
// onto another agent.
func TestTheCursorFollowsAnEndedAgentIntoRecent(t *testing.T) {
	s, h, _, _ := newState(t)
	pid := s.host.Project().ID
	s.agents.Started = map[string]StartedAgent{
		"ag1":   {At: time.Now(), ProjectID: pid},
		"other": {At: time.Now(), ProjectID: pid},
	}
	n, err := h.tree.AddAgentNode(tree.RootID, "ag1", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Process.TmuxSession, n.LiveKey, n.ClaudeID = "ag1", "tmux:ag1", "tmux:ag1"
	s.PointAgentsAt("tmux:ag1")
	if row, ok := s.CursorRow(); !ok || row.Key != "tmux:ag1" {
		t.Fatalf("cursor on %q (%v)", row.Key, ok)
	}

	// It ends: its row goes, its record is ended, and the history lists it.
	delete(s.agents.Started, "ag1")
	n.Status = tree.StatusKilled
	day := s.HistoryNow()
	s.history.Today = []workspace.HistoryRecord{{Name: "ag1", ProjectID: pid, Ended: day, HowItEnded: workspace.EndedVanished}}
	row, ok := s.CursorRow()
	if !ok || row.Key != "head:"+RecentKey {
		t.Fatalf("after the end the cursor is on %q (%v), want Recent's heading", row.Key, ok)
	}

	// With Recent open, an agent that ends takes the cursor to its own line.
	s.history.Open = true
	o, err := h.tree.AddAgentNode(tree.RootID, "other", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	o.Process.TmuxSession, o.LiveKey, o.ClaudeID = "other", "tmux:other", "tmux:other"
	s.PointAgentsAt("tmux:other")
	if row, ok := s.CursorRow(); !ok || row.Key != "tmux:other" {
		t.Fatalf("cursor on %q (%v)", row.Key, ok)
	}
	delete(s.agents.Started, "other")
	o.Status = tree.StatusKilled
	s.history.Today = append([]workspace.HistoryRecord{{Name: "other", ProjectID: pid, Ended: day, HowItEnded: workspace.EndedVanished}}, s.history.Today...)
	if row, ok := s.CursorRow(); !ok || row.ProjectID != RecentKey || row.Name != "other" {
		t.Fatalf("with Recent open the cursor is on %q %q (%v), want other's line", row.Key, row.Name, ok)
	}
}
