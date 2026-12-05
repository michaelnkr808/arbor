package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
)

// The "N finished" row in the Agents view.

func TestFinishedWorkersCollapseButRunningAndBlockedStayShown(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle,
		worker("run", "running one", false, crew.Report{}),
		worker("blk", "blocked one", true, blockedReport("r1", "which option?")),
		worker("d1", "done one", true, doneReport),
		worker("d2", "done two", true, doneReport),
		worker("end", "ended quietly", true, crew.Report{}),
	)
	s.agents.CursorKey = "claude:L1"
	s.Fold("o")
	for _, key := range []string{"worker:L1:run", "worker:L1:blk"} {
		if !hasRow(s, key) {
			t.Errorf("%s must always be shown", key)
		}
	}
	for _, key := range []string{"worker:L1:d1", "worker:L1:d2", "worker:L1:end"} {
		if hasRow(s, key) {
			t.Errorf("%s should be behind the finished row", key)
		}
	}
	group := findRow(t, s, "finished:claude:L1")
	if !strings.Contains(group.Name, "3 finished") {
		t.Errorf("group = %q, want 3 finished", group.Name)
	}
}

func TestFinishedRowEnterOpensAndClosesIt(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle,
		worker("run", "running one", false, crew.Report{}),
		worker("d1", "done one", true, doneReport))
	s.agents.CursorKey = "claude:L1"
	s.Fold("o")
	s.agents.CursorKey = "finished:claude:L1"
	s.HandleKey(keyEnter())
	if !hasRow(s, "worker:L1:d1") || !strings.HasPrefix(findRow(t, s, "finished:claude:L1").Name, MarkOpen) {
		t.Fatalf("enter did not open the row: %q", rowNames(s))
	}
	if s.agents.CursorKey != "finished:claude:L1" {
		t.Errorf("cursor moved to %q", s.agents.CursorKey)
	}
	s.HandleKey(keyEnter())
	if hasRow(s, "worker:L1:d1") {
		t.Error("a second enter did not close the row")
	}
}

func TestFinishedRowZaZoZc(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle,
		worker("run", "running one", false, crew.Report{}),
		worker("d1", "done one", true, doneReport))
	s.agents.CursorKey = "claude:L1"
	s.Fold("o")
	s.agents.CursorKey = "finished:claude:L1"
	s.Fold("o")
	if !hasRow(s, "worker:L1:d1") {
		t.Error("zo did not open the finished row")
	}
	s.Fold("c")
	if hasRow(s, "worker:L1:d1") || s.agents.CursorKey != "finished:claude:L1" {
		t.Errorf("zc: cursor %q", s.agents.CursorKey)
	}
	s.Fold("a")
	if !hasRow(s, "worker:L1:d1") {
		t.Error("za did not open it")
	}
	// The project and the lead's own fold are untouched.
	if s.agents.Folded[alpha.ID] || !hasRow(s, "worker:L1:run") {
		t.Error("the finished row's keys folded something else")
	}
}

func TestFinishedStateIsPerLead(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle, worker("d1", "done", true, doneReport))
	s.agents.CursorKey = "claude:L1"
	s.Fold("o")
	s.agents.CursorKey = "finished:claude:L1"
	s.Fold("o")
	if !s.agents.FinishedOpen["claude:L1"] || s.agents.FinishedOpen["claude:L2"] {
		t.Errorf("open state = %v", s.agents.FinishedOpen)
	}
}

func TestTheTreeStillSeesEveryWorker(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle,
		worker("run", "running one", false, crew.Report{}),
		worker("d1", "done one", true, doneReport))
	found := map[string]bool{}
	for _, e := range s.TreeEntries() {
		found[e.Key] = true
		if strings.HasPrefix(e.Key, "finished:") {
			t.Errorf("the finished row became a Tree entry: %+v", e)
		}
	}
	if !found["worker:L1:run"] || !found["worker:L1:d1"] {
		t.Errorf("tree entries = %v: every worker must still have a node", found)
	}
}

// Every key on the finished row must be safe: the row is not an agent.
func TestKeysOnTheFinishedRowDoNothingBad(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle, worker("d1", "done", true, doneReport))
	s.agents.CursorKey = "claude:L1"
	s.Fold("o")
	for _, k := range []string{"r", "A", "d", "s", "e", "a", "R", ">", "n", "x", "1", "y", "p", "t"} {
		s.agents.CursorKey = "finished:claude:L1"
		s.HandleKey(keyRunes(k)) // must not panic
		if !hasRow(s, "finished:claude:L1") {
			t.Fatalf("%s lost the row", k)
		}
	}
	_ = s.agentsDetail(100, 30) // the pane for the row draws too
}
