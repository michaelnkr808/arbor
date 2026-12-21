package agentsview

import (
	"errors"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/workspace"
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

// Every worker is a row, its lead's row key with it, also the worker of a
// lead the rows leave out (a session in one of the owner's own terminals,
// which this Arbor can't open): other commands refuse it as a lead's worker,
// and only :restart's plan leaves it out (agentops withListedLeads).
func TestRestartRowsNameEachWorkersLead(t *testing.T) {
	s, _, alpha, _ := newState(t)
	term := claudecode.Session{ID: "T1", Name: "T1", Kind: claudecode.KindInteractive, State: claudecode.StateIdle}
	place(s, map[string]workspace.Project{"L1": alpha, "T1": alpha}, session("L1", claudecode.StateIdle), term)
	s.agents.Crews = map[string]crew.Lead{
		"L1": {Workers: threeWorkersAndADoneOne()},
		"T1": {Workers: []crew.Worker{worker("t1", "someone else's job", false, crew.Report{})}},
	}
	leadKey, termRow := "", false
	byLead := map[string]int{}
	for _, r := range s.RestartRows() {
		switch {
		case r.Worker:
			byLead[r.LeadKey]++
		case r.ListID == "L1":
			leadKey = r.Key
		case r.ListID == "T1":
			termRow = true
		}
	}
	if leadKey == "" || termRow {
		t.Fatalf("lead key %q, terminal session listed %v", leadKey, termRow)
	}
	if byLead[leadKey] != 4 || len(byLead) != 2 {
		t.Errorf("worker rows by lead = %v, want the tmux lead's 4 and the terminal lead's 1", byLead)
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
