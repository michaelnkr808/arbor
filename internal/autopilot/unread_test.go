package autopilot

import (
	"context"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func (g *rig) setUnread(unread bool) {
	a := g.agents["%1"]
	a.State, a.Unread = "idle", unread
	g.agents["%1"] = a
}

func TestAnIdleFromAnEarlierLookIsNoAnswerForTheAutopilot(t *testing.T) {
	g := newRig(t)
	var paused []Target
	d := g.deps()
	d.Usage = nil
	d.PauseAgent = func(_ context.Context, t Target) error {
		paused = append(paused, t)
		return nil
	}
	r := NewRunner(d)
	g.startAs(programs.ByID(programs.IDCodex).Program)
	g.setUnread(false)
	g.tick(r)
	for range 4 {
		g.now = g.now.Add(IdleFor)
		g.setUnread(true)
		g.tick(r)
	}
	if n := g.count(nudgeWords); n != 0 {
		t.Fatalf("%d nudges while its screen was not read", n)
	}
	g.setUnread(false)
	g.tick(r)
	g.now = g.now.Add(IdleFor)
	g.tick(r)
	if n := g.count(nudgeWords); n != 1 {
		t.Fatalf("%d nudges once it was read idle again, want one", n)
	}

	if _, err := (Store{Home: g.home}).Change(func(s *State) error {
		s.Phase, s.Pause, s.PauseAt, s.WrapSent, s.StopWhy = PhaseStopping, true, g.now, g.now, "a test"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	g.now = g.now.Add(2 * time.Minute)
	g.setUnread(true)
	g.tick(r)
	if len(paused) != 0 {
		t.Fatal("paused on an idle that was not read")
	}
	g.setUnread(false)
	g.tick(r)
	if len(paused) != 1 {
		t.Errorf("read idle after its wrap-up, and paused %d times", len(paused))
	}
}
