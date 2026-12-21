package agentsview

import (
	"context"
	"testing"
)

func (r *pollRig) deleteHere(t *testing.T, id string) (string, pollAgent) {
	t.Helper()
	key := r.rowOf(t, id).Key
	r.s.PointAgentsAt(key)
	r.h.notice = ""
	aim, row := r.s.DeleteTarget()
	if aim != DeleteNode || row.Key != key {
		t.Fatalf("d on %s: aim %v on %q, notice %q", id, aim, row.Key, r.h.notice)
	}
	gone := r.deleteInAnotherWindow(t, id)
	r.s.RowDeleted(r.web.ID, "", key, id)
	return key, gone
}

func TestAnAgentDeletedHereStaysGoneWhileTheListNamesIt(t *testing.T) {
	for _, alone := range []bool{false, true} {
		name := "with another agent"
		if alone {
			name = "the last agent"
		}
		t.Run(name, func(t *testing.T) {
			r := deletedElsewhereRig(t, true, alone)
			got := r.heard(t)
			key, gone := r.deleteHere(t, "s-d1")
			moved := r.s.agents.CursorKey
			if moved == key {
				t.Fatal("the cursor stayed on the deleted row")
			}
			for poll := 1; poll <= 5; poll++ {
				r.pollStillListing(t, gone)
				r.noRowOf(t, poll, "s-d1", "d1")
				if r.s.agents.CursorKey != moved {
					t.Errorf("poll %d: the cursor moved from %q to %q", poll, moved, r.s.agents.CursorKey)
				}
				r.s.agents.CursorKey = key
				r.dSaysGone(t, poll)
				r.s.agents.CursorKey = moved
				if r.s.agents.PollErr != "" {
					t.Errorf("poll %d: the window says %q although Claude listed the agent", poll, r.s.agents.PollErr)
				}
			}
			noEventsOf(t, *got, key)
			r.poll(t)
			if _, kept := r.s.agents.leftPanes["s-d1"]; kept {
				t.Error("still remembered after the list stopped naming it")
			}
		})
	}
}

func TestASessionDeletedHereThatRunsAgainShowsItsRow(t *testing.T) {
	for _, placed := range []bool{true, false} {
		name := "in a tmux pane"
		if !placed {
			name = "in a terminal"
		}
		t.Run(name, func(t *testing.T) {
			r := deletedElsewhereRig(t, true, false)
			_, gone := r.deleteHere(t, "s-d1")
			r.pollStillListing(t, gone)
			again := gone
			again.pid, again.wrappers = 4300, []int{710}
			r.add(t, again)
			r.procs.starts[710] = "Fri Nov 13 05:00:00 2026"
			if !placed {
				all := r.s.desk.ReadProcessTable
				r.s.desk.ReadProcessTable = func(ctx context.Context) (map[int]int, error) {
					parents, err := all(ctx)
					delete(parents, 4300)
					return parents, err
				}
			}
			r.poll(t)
			if row := r.rowOf(t, "s-d1"); placed && (row.TmuxName != "d1" || row.State == "terminal") {
				t.Fatalf("the session running again in its pane: %+v", row)
			}
		})
	}
}

func TestAPauseThenResumeAndARestartKeepTheirRows(t *testing.T) {
	for _, how := range []string{"pause then resume", "restart"} {
		t.Run(how, func(t *testing.T) {
			r := deletedElsewhereRig(t, true, false)
			stopped := r.deleteInAnotherWindow(t, "s-d1")
			if how == "pause then resume" {
				r.pollStillListing(t, stopped)
				r.poll(t)
			}
			again := stopped
			again.pid, again.wrappers = 4300, []int{710}
			r.add(t, again)
			r.procs.starts[710] = "Fri Nov 13 05:00:00 2026"
			for poll := 1; poll <= 3; poll++ {
				r.poll(t)
				if row := r.rowOf(t, "s-d1"); row.TmuxName != "d1" || row.State == "terminal" {
					t.Fatalf("poll %d after the %s: %+v", poll, how, row)
				}
			}
		})
	}
}
