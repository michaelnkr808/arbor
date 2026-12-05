package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
)

// A worker that ended on a BLOCKED report is not a running process: it waits in
// its transcript, and closing, restarting or deleting its lead kills nothing.
// The owner hit it: :close on a lead said "2 workers still running" while the
// lead's two workers had both ended on BLOCKED (their meta.json says finished).
// liveWorkers, and so RestartRow.LiveWorkers that :close, :restart and the
// autopilot read, counts only the workers whose process still runs.
func TestAWorkerThatEndedBlockedIsNotRunning(t *testing.T) {
	s, _, alpha, _ := newState(t)
	live := func(workers ...crew.Worker) (int, int) {
		withCrew(s, alpha, "L1", claudecode.StateIdle, workers...)
		for _, r := range s.RestartRows() {
			if r.ListID == "L1" {
				return s.liveWorkers("L1"), r.LiveWorkers
			}
		}
		t.Fatal("the lead is not in the restart rows")
		return 0, 0
	}
	for _, c := range []struct {
		name    string
		workers []crew.Worker
		want    int
	}{
		{"one ended BLOCKED and one ended DONE", []crew.Worker{
			worker("w1", "pick color", true, blockedReport("r1", "which color?")),
			worker("w2", "old job", true, doneReport),
		}, 0},
		{"two ended BLOCKED", []crew.Worker{
			worker("w1", "pick color", true, blockedReport("r1", "which color?")),
			worker("w2", "pick size", true, blockedReport("r2", "which size?")),
		}, 0},
		{"one running (meta not finished, no report)", []crew.Worker{
			worker("w1", "pick color", true, blockedReport("r1", "which color?")),
			worker("w2", "write docs", false, crew.Report{}),
		}, 1},
		{"a BLOCKED worker whose meta is not finished is still running", []crew.Worker{
			worker("w1", "pick color", false, blockedReport("r1", "which color?")),
		}, 1},
		{"a finished worker with no report", []crew.Worker{
			worker("w1", "old", true, crew.Report{}),
		}, 0},
	} {
		if got, row := live(c.workers...); got != c.want || row != c.want {
			t.Errorf("%s: liveWorkers = %d, RestartRow.LiveWorkers = %d, want %d", c.name, got, row, c.want)
		}
	}
}

// What the BLOCKED worker means to the owner does not change: its row still
// says BLOCKED, the workers line still counts it as needing you, and the
// lead's d refusal stays quiet (nothing runs).
func TestABlockedWorkerStillNeedsYouAndDoesNotBlockD(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle, worker("w1", "pick color", true, blockedReport("r1", "which color?")))
	if got := findRow(t, s, "workers:claude:L1").Name; got != MarkFolded+" 1 worker · 1 needs you" {
		t.Errorf("workers line = %q", got)
	}
	if why := s.deleteRefusal(findRow(t, s, "claude:L1")); why != "" {
		t.Errorf("d refused a lead whose only worker ended BLOCKED: %q", why)
	}
	s.agents.Crews["L1"] = crew.Lead{Workers: []crew.Worker{worker("w1", "write docs", false, crew.Report{})}}
	if why := s.deleteRefusal(findRow(t, s, "claude:L1")); why == "" {
		t.Error("d did not refuse a lead with a running worker")
	}
}
