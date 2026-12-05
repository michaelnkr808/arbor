package agentsview

import (
	"errors"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
)

// RestartRows carries how many of a lead's workers are still going, counted
// the way d counts them: only workers still running (one that ended on a BLOCKED
// report is not running, see live_workers_test.go).
func TestRestartRowsCarryTheLiveWorkerCount(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle, threeWorkersAndADoneOne()...)
	find := func() RestartRow {
		for _, r := range s.RestartRows() {
			if r.ListID == "L1" {
				return r
			}
		}
		t.Fatal("the lead is not in the restart rows")
		return RestartRow{}
	}
	if got := find().LiveWorkers; got != 2 {
		t.Errorf("LiveWorkers = %d, want 2", got)
	}
	s.agents.Crews["L1"] = crew.Lead{Workers: []crew.Worker{worker("w4", "old", true, doneReport)}}
	if got := find().LiveWorkers; got != 0 {
		t.Errorf("only finished workers: LiveWorkers = %d, want 0", got)
	}
}

// An agent with no crew is not marked unreadable; a lead whose crew could not
// be read is.
func TestRestartRowsMarkAnUnreadableCrewOnly(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle)
	find := func() RestartRow {
		for _, r := range s.RestartRows() {
			if r.ListID == "L1" {
				return r
			}
		}
		t.Fatal("the agent is not in the restart rows")
		return RestartRow{}
	}
	if got := find(); got.CrewUnreadable || got.LiveWorkers != 0 {
		t.Errorf("no crew: %+v", got)
	}
	s.agents.Crews["L1"] = crew.Lead{Err: errors.New("bad worker file")}
	if !find().CrewUnreadable {
		t.Error("an unreadable crew is not marked")
	}
}

// An agent Arbor did not start (an outside row) carries the live count too.
func TestRestartRowsCarryTheLiveCountForAnOutsideLead(t *testing.T) {
	r := newFilingRig(t)
	sess := r.outsideSession("O1", "out")
	r.poll(r.s, []claudecode.Session{sess}, map[string]string{"O1": "out"}, "out")
	r.s.agents.Crews = map[string]crew.Lead{"O1": {Workers: threeWorkersAndADoneOne()}}
	for _, row := range r.s.RestartRows() {
		if row.ListID == "O1" {
			if !row.Outside || row.LiveWorkers != 2 {
				t.Errorf("row = %+v", row)
			}
			return
		}
	}
	t.Fatal("the outside lead is not in the restart rows")
}
