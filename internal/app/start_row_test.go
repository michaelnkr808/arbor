package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// startScene is two agents listed side by side, alpha and beta, on the one
// screen, with the cursor never moved: it rests on the start row.
type startScene struct {
	*deskEnv
	nodes map[string]*tree.Node // by name
	start string                // the name of the start row's agent
	other string                // the neighbour's
}

func newStartScene(t *testing.T) *startScene {
	t.Helper()
	e := newDeskEnv(t)
	e.listing(finished("aaaa1111", "alpha", e.a.Path), finished("bbbb2222", "beta", e.a.Path))
	s := &startScene{deskEnv: e, nodes: map[string]*tree.Node{
		"alpha": addClaudeNode(t, e.m, "aaaa1111", "alpha", "idle"),
		"beta":  addClaudeNode(t, e.m, "bbbb2222", "beta", "idle"),
	}}
	pollAndLook(t, e.claudeEnv)
	oneOnAt(e.m, 100, 40)
	e.m.showViewRaw(common.ViewAgents)
	row, ok := e.m.agents.CursorRow()
	if !ok {
		t.Fatalf("no start row: %v", rowNames(e.m))
	}
	for name := range s.nodes {
		if strings.HasPrefix(row.Name, name) {
			s.start = name
		} else {
			s.other = name
		}
	}
	if s.start == "" {
		t.Fatalf("the start row %q is neither agent: %v", row.Key, rowNames(e.m))
	}
	e.m.View()
	return s
}

// settledScreen draws m and lets the cursor's row stay on screen past the
// time a row the cursor moved to on its own must be seen before keys act on
// it (agentsview cursorSettle): a scene that starts where the owner has
// looked at the list for a while.
func settledScreen(m *Model) {
	now := time.Now()
	m.agents.SetClock(func() time.Time { return now })
	m.View()
	now = now.Add(time.Second)
}

func (s *startScene) key(k string) {
	_, cmd := s.m.Update(keyMsg(k))
	feed(s.m, cmd)
}

// Item 6 of the #192 review: before the owner has moved, the cursor's start
// row follows its agent. When that agent is paused, with the other agent next
// in line, w pressed at once never acts on the neighbour.
func TestWRightAfterThePauseOfTheStartRowsAgentNeverActsOnTheNeighbour(t *testing.T) {
	s := newStartScene(t)
	ids := map[string]string{"alpha": "aaaa1111", "beta": "bbbb2222"}
	s.nodes[s.start].Paused = true
	// Paused: its process is gone. The neighbour needs you now, so a start
	// row picked again would be the neighbour's.
	s.listing(blocked(ids[s.other], s.other, s.a.Path))
	pollAndLook(t, s.claudeEnv)
	s.m.notice = ""
	s.key("w") // at once, before any redraw
	row, ok := s.m.agents.CursorRow()
	if !ok || !strings.HasPrefix(row.Name, s.start) || strings.Contains(s.m.notice, s.other) || s.nodes[s.other].Paused {
		t.Fatalf("w right after the pause: %q, with the cursor on %q (%v); want %s's row, never the neighbour %s (rows %v)",
			s.m.notice, row.Name, ok, s.start, s.other, rowNames(s.m))
	}
}

// The tester's must-fix 2 on the #192 rerun: the start row's agent ended in
// another window. Its row leaves the list a poll before its record says it
// ended. In between no row is selected (as for a moved cursor), never the
// neighbour; once the record has ended the cursor is on Recent.
func TestTheStartRowWaitsForItsEndedAgentsRecentLine(t *testing.T) {
	s := newStartScene(t)
	ids := map[string]string{"alpha": "aaaa1111", "beta": "bbbb2222"}
	s.listing(finished(ids[s.other], s.other, s.a.Path)) // its process is gone; its record still runs
	pollAndLook(t, s.claudeEnv)
	s.m.View()
	if row, ok := s.m.agents.CursorRow(); ok {
		t.Fatalf("with the agent's row gone and its record running the cursor is on %q, want no row", row.Name)
	}
	for _, k := range []string{"w", "d", "r"} {
		s.m.notice = ""
		s.key(k)
		if strings.Contains(s.m.notice, s.other) || s.m.agents.PromptOpen() || s.m.agents.ReplyOpen() || s.nodes[s.other].Paused {
			t.Fatalf("%s acted on the neighbour %s: %q", k, s.other, s.m.notice)
		}
		s.key("esc")
	}
	s.nodes[s.start].Status = tree.StatusKilled // the record ends, and Recent keeps its line
	h := s.m.agents.History()
	h.Today = []workspace.HistoryRecord{{Name: s.nodes[s.start].Process.TmuxSession, ProjectID: s.a.ID, Ended: time.Now(), HowItEnded: workspace.EndedVanished}}
	s.m.View()
	if row, ok := s.m.agents.CursorRow(); !ok || row.ProjectID != agentsview.RecentKey {
		t.Fatalf("after the record ended the cursor is on %q (%v), want Recent: %v", row.Key, ok, rowNames(s.m))
	}
}

// With nothing to follow (the agent and its record went), the start row is
// picked again, and every acting key is refused until the mark has been on
// screen there for 0.4 s; then the keys act.
func TestKeysRightAfterTheStartRowWasPickedAgainAreRefused(t *testing.T) {
	s := newStartScene(t)
	ids := map[string]string{"alpha": "aaaa1111", "beta": "bbbb2222"}
	if err := s.m.tree.RemoveNode(s.nodes[s.start].ID); err != nil {
		t.Fatal(err)
	}
	s.listing(finished(ids[s.other], s.other, s.a.Path))
	pollAndLook(t, s.claudeEnv)
	for _, k := range []string{"w", "d", "r"} {
		s.m.notice = ""
		s.key(k)
		if !strings.Contains(s.m.notice, "The list changed; look again") {
			t.Errorf("%s at once: %q, want the list-changed refusal", k, s.m.notice)
		}
	}
	for _, c := range []func(){func() { s.m.closeCommand("") }} {
		s.m.notice = ""
		c()
		if !strings.Contains(s.m.notice, "The list changed; look again") || s.m.closing.phase != closeNone {
			t.Errorf(":close at once: %q", s.m.notice)
		}
	}
	if s.nodes[s.other].Paused {
		t.Fatal("a key acted on the row that took the old one's place")
	}
	// The redraw that shows the new row starts the 0.4 s it must be on
	// screen; a key in that time is still refused, one after it acts.
	now := time.Now()
	s.m.agents.SetClock(func() time.Time { return now })
	s.m.View()
	s.m.notice = ""
	s.key("w")
	if !strings.Contains(s.m.notice, "The list changed") {
		t.Errorf("w a moment after the redraw: %q, want the refusal", s.m.notice)
	}
	now = now.Add(400 * time.Millisecond)
	s.m.View()
	s.m.notice = ""
	s.key("w")
	if strings.Contains(s.m.notice, "The list changed") {
		t.Errorf("after 0.4 s on screen w still refused: %q", s.m.notice)
	}
}

// When both agents go, the start row picked again is the project's heading:
// w, :close and :restart there would act on the whole project, which the
// owner never saw under the cursor. Each refuses until a redraw.
func TestProjectKeysRightAfterTheStartRowFellOnTheHeadingAreRefused(t *testing.T) {
	s := newStartScene(t)
	for _, n := range s.nodes {
		if err := s.m.tree.RemoveNode(n.ID); err != nil {
			t.Fatal(err)
		}
	}
	s.listing()
	for i := 0; i < 4; i++ { // an empty list is believed after a few polls in a row
		pollAndLook(t, s.claudeEnv)
	}
	row, ok := s.m.agents.CursorRow()
	if !ok || !row.Head {
		t.Fatalf("the start row picked again is %q (%v), want the heading: %v", row.Key, ok, rowNames(s.m))
	}
	for what, run := range map[string]func(){
		"w":        func() { s.key("w") },
		":close":   func() { s.m.closeCommand("") },
		":restart": func() { s.m.restartCommand("") },
	} {
		s.m.notice = ""
		run()
		if !strings.Contains(s.m.notice, "The list changed; look again") || s.m.pauseAll != nil || s.m.closeAll != nil {
			t.Errorf("%s on the heading at once: %q", what, s.m.notice)
		}
	}
}
