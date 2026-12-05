package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// d's own half (agents_delete.go): what a row can be deleted as, the plain
// reasons it can't, and what the list does when an agent is deleted.

func TestDeleteTargetSaysWhatDDoesOnEachKindOfRow(t *testing.T) {
	s, h, alpha, _ := newState(t)
	// a finished lead is a background session; a lead with a running worker is refused
	withCrew(s, alpha, "L1", claudecode.StateIdle,
		worker("w1", "running", false, crew.Report{}),
		worker("w2", "done", true, doneReport))
	s.Fold("o")
	s.agents.CursorKey = "claude:L1"
	if aim, _ := s.DeleteTarget(); aim != DeleteNothing || !strings.Contains(h.notice, "still has 1 worker running") {
		t.Errorf("lead with a running worker: aim %v, notice %q", aim, h.notice)
	}
	s.agents.Crews["L1"] = crew.Lead{Workers: []crew.Worker{worker("w2", "done", true, doneReport)}}
	if aim, row := s.DeleteTarget(); aim != DeleteNode || row.Key != "claude:L1" {
		t.Errorf("lead (in tmux) whose workers all finished: aim %v on %q, notice %q", aim, row.Key, h.notice)
	}
	// a worker and the workers line
	s.agents.Crews["L1"] = crew.Lead{Workers: []crew.Worker{worker("w1", "running", false, crew.Report{})}}
	s.agents.CursorKey = "worker:L1:w1"
	s.Fold("o")
	s.agents.CursorKey = "worker:L1:w1"
	if aim, _ := s.DeleteTarget(); aim != DeleteNothing || !strings.Contains(h.notice, "belongs to its lead") {
		t.Errorf("worker: aim %v, notice %q", aim, h.notice)
	}
	s.agents.CursorKey = workersKey("claude:L1")
	if aim, _ := s.DeleteTarget(); aim != DeleteNothing || !strings.Contains(h.notice, "lead's workers") {
		t.Errorf("workers line: aim %v, notice %q", aim, h.notice)
	}
	// a tmux agent goes to the Tree (a node ends it)
	place(s, map[string]workspace.Project{"T1": alpha}, session("T1", claudecode.StateIdle))
	s.agents.TmuxNames = map[string]string{"T1": "keen"}
	s.agents.Crews = nil
	s.agents.CursorKey = "claude:T1"
	if aim, row := s.DeleteTarget(); aim != DeleteNode || row.Key != "claude:T1" {
		t.Errorf("tmux agent: aim %v, notice %q", aim, h.notice)
	}
	// nothing under the cursor
	s.agents.CursorKey = "claude:gone"
	if aim, _ := s.DeleteTarget(); aim != DeleteNothing || !strings.Contains(h.notice, "is gone") {
		t.Errorf("gone row: aim %v, notice %q", aim, h.notice)
	}
}

func TestRowDeletedMovesTheCursorAndDropsTheSession(t *testing.T) {
	s, _, alpha, _ := newState(t)
	place(s, map[string]workspace.Project{"A1": alpha, "B1": alpha, "C1": alpha},
		session("A1", claudecode.StateIdle), session("B1", claudecode.StateIdle), session("C1", claudecode.StateIdle))
	s.agents.CursorKey = "claude:B1"
	s.RowDeleted(s.host.Project().ID, "", "claude:B1", "B1")
	if s.sessionByID("B1") != nil || hasRow(s, "claude:B1") {
		t.Error("the session is still listed")
	}
	if k := s.agents.CursorKey; k != "claude:C1" && k != "claude:A1" {
		t.Errorf("the cursor is on %q, want a neighbour", k)
	}
	if _, ok := s.CursorRow(); !ok {
		t.Error("the cursor is on no row")
	}
	// the last row of a project: the cursor goes up, and with none left, to the heading
	s.agents.CursorKey = "claude:C1"
	s.RowDeleted(s.host.Project().ID, "", "claude:C1", "C1")
	s.RowDeleted(s.host.Project().ID, "", "claude:A1", "A1")
	if row, ok := s.CursorRow(); !ok || row.Key == "claude:C1" {
		t.Errorf("cursor row %+v ok %v", row, ok)
	}
}

// A poll that began before a delete must not list the deleted session; a later
// poll, and a session that was never deleted, are untouched.
func TestWithoutDeletedIgnoresOnlyOlderPolls(t *testing.T) {
	s, _, alpha, _ := newState(t)
	place(s, map[string]workspace.Project{"A1": alpha}, session("A1", claudecode.StateIdle))
	began := time.Now().Add(-time.Second)
	s.RowDeleted(s.host.Project().ID, "", "claude:A1", "A1")
	list := []claudecode.Session{session("A1", claudecode.StateIdle), session("B1", claudecode.StateIdle)}
	if got := s.withoutDeleted(list, began); len(got) != 1 || got[0].ID != "B1" {
		t.Errorf("an older poll kept %v", got)
	}
	if got := s.withoutDeleted(list, time.Now().Add(time.Second)); len(got) != 2 {
		t.Errorf("a later poll lost a session: %v", got)
	}
}
