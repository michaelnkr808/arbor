package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Before the owner has moved, the cursor sits on the start row. On main, when
// that row's agent was paused, restarted or closed, its row went, and the
// start row was picked again: often the next agent in line, so a w or d
// pressed at once acted on that neighbour. The start row follows its agent
// by the same rule as a moved cursor; only when there is nothing to follow
// is the start row picked again, and the acting keys refuse until a redraw
// shows the mark there.
func TestTheStartRowFollowsItsAgentNeverTheNeighbour(t *testing.T) {
	s, h, _, _ := newState(t)
	pid := s.host.Project().ID
	s.agents.Started = map[string]StartedAgent{
		"ag1": {At: time.Now(), ProjectID: pid},
		"ag2": {At: time.Now(), ProjectID: pid},
	}
	s.agents.Polled = true
	first, ok := s.CursorRow()
	if !ok || s.agents.CursorKey != "" {
		t.Fatalf("no start row (%v) or the cursor counts as moved (%q)", ok, s.agents.CursorKey)
	}
	name := first.TmuxName // the start row's agent; the other is the neighbour
	n, err := h.tree.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Process.TmuxSession, n.LiveKey, n.ClaudeID = name, "tmux:"+name, "tmux:"+name
	if row, _ := s.CursorRow(); row.Key != "tmux:"+name {
		t.Fatalf("start row %q, want tmux:%s", row.Key, name)
	}

	// Paused: its starting row goes; its record's row stands for it.
	delete(s.agents.Started, name)
	n.Paused, n.LiveKey = true, ""
	if row, ok := s.CursorRow(); !ok || row.Key != NodeRowKey(pid, n.ID) {
		t.Fatalf("after the pause the start row is %q (%v), want %s's paused row", row.Key, ok, name)
	}
	if why := s.CursorJumped("w"); why != "" {
		t.Fatalf("a follow refused the keys: %q", why)
	}

	// Restarted (or closed: a new process under the same record).
	n.Paused, n.LiveKey = false, "tmux:"+name
	s.agents.Started[name] = StartedAgent{At: time.Now(), ProjectID: pid}
	if row, ok := s.CursorRow(); !ok || row.Key != "tmux:"+name {
		t.Fatalf("after the restart the start row is %q (%v)", row.Key, ok)
	}

	// Ended: Recent keeps its line, and the start row goes there.
	delete(s.agents.Started, name)
	n.Status, n.LiveKey = tree.StatusKilled, ""
	s.history.Today = []workspace.HistoryRecord{{Name: name, ProjectID: pid, Ended: s.HistoryNow(), HowItEnded: workspace.EndedVanished}}
	if row, ok := s.CursorRow(); !ok || row.Key != "head:"+RecentKey {
		t.Fatalf("after the end the start row is %q (%v), want Recent's heading", row.Key, ok)
	}
	if s.CursorJumped("d") != "" {
		t.Fatal("following into Recent refused the keys")
	}
}

// With nothing to follow (the agent went with no record and no Recent line),
// the start row is picked again; every acting key refuses until a redraw has
// shown the mark on it and it has been there for cursorSettle.
func TestAStartRowPickedAgainRefusesUntilShown(t *testing.T) {
	s, _, _, _ := newState(t)
	pid := s.host.Project().ID
	s.agents.Started = map[string]StartedAgent{
		"ag1": {At: time.Now(), ProjectID: pid},
		"ag2": {At: time.Now(), ProjectID: pid},
	}
	s.agents.Polled = true
	first, _ := s.CursorRow()
	delete(s.agents.Started, first.TmuxName)
	row, ok := s.CursorRow()
	if !ok || row.Key == first.Key {
		t.Fatalf("no start row picked again: %q (%v)", row.Key, ok)
	}
	for _, what := range []string{"w", "d", "r", ":close", ":restart"} {
		if why := s.CursorJumped(what); !strings.Contains(strings.ToLower(why), "the list changed; look again") {
			t.Errorf("%s right after the jump: %q", what, why)
		}
	}
	if why := s.deleteRefusal(row); why == "" {
		t.Error("d acted on the row that took the old one's place")
	}
	// A redraw shows the mark there; the keys refuse until it has been on
	// screen for cursorSettle.
	now := time.Now()
	s.SetClock(func() time.Time { return now })
	s.CursorShown()
	now = now.Add(cursorSettle - time.Millisecond)
	s.CursorShown()
	if why := s.CursorJumped("w"); why == "" {
		t.Error("w acted on a row on screen for less than cursorSettle")
	}
	now = now.Add(time.Millisecond)
	if why := s.CursorJumped("w"); why != "" {
		t.Errorf("after cursorSettle on screen: %q", why)
	}
}
