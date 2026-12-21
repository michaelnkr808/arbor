package app

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestAStartedAgentMovedIntoAnotherTmuxSessionNeverReadsAsks(t *testing.T) {
	e := newDeskEnv(t)
	canStart(e.m)
	e.hostInTmux("arbor-live-one", 400, 500)
	e.m.agents.Inner().Started["arbor-live-one"] = agentsview.StartedAgent{At: time.Now().Add(-10 * time.Minute), Pane: "%400", PID: 400, ProjectID: e.a.ID}
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "idle", "idle"))
	e.poll(t)
	e.poll(t)
	e.setSessions("arbor-live-one", "other")
	e.setPanes("400\tother\t%400")
	e.poll(t)
	e.poll(t)
	rows := 0
	for _, r := range e.m.agents.AgentRows() {
		if r.Head {
			continue
		}
		rows++
		if w, _ := oneStateOf(r); w == "asks" || r.Warn || r.Key == "tmux:arbor-live-one" {
			t.Errorf("after the join row %q (%s) reads %q, warn %v", r.Key, r.Name, w, r.Warn)
		}
	}
	if rows != 1 {
		t.Errorf("the moved agent has %d rows, want 1", rows)
	}
}
