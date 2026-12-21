package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestASecondAgentUnderAReusedNameGetsItsOwnRecord(t *testing.T) {
	e := newDeskEnv(t)
	e.hostInTmux("arbor-live-one", 400, 500)
	keep := working("bg000002", "other", e.a.Path)
	first := interactive("i0000001", "x", e.a.Path, 500, "working", "busy")
	first.SessionID = "conv-one"
	e.listing(first, keep)
	e.poll(t)
	first.State, first.Status = "done", "idle"
	e.listing(first, keep)
	settle(e.m, e.poll(t))
	e.listing(keep)
	for range agentsview.MissesToRemove + 1 {
		settle(e.m, e.poll(t))
	}
	if recs := todaysRecords(t, e); len(recs) != 1 {
		t.Fatalf("the first agent wrote %d records, want 1: %+v", len(recs), recs)
	}

	e.hostInTmux("arbor-live-one", 600, 700)
	second := interactive("i0000002", "x", e.a.Path, 700, "idle", "idle")
	second.SessionID = "conv-two"
	e.listing(second, keep)
	settle(e.m, e.poll(t))
	settle(e.m, e.poll(t))
	e.listing(keep)
	for range agentsview.MissesToRemove + 1 {
		settle(e.m, e.poll(t))
	}

	recs := todaysRecords(t, e)
	if len(recs) != 2 {
		t.Fatalf("records = %+v, want one for each conversation", recs)
	}
	byConv := map[string]workspace.HistoryRecord{}
	for _, r := range recs {
		byConv[r.Conversation] = r
	}
	if r, ok := byConv["conv-one"]; !ok || r.HowItEnded != workspace.EndedFinished {
		t.Errorf("first conversation's record = %+v, want it finished", r)
	}
	if r, ok := byConv["conv-two"]; !ok || r.HowItEnded != workspace.EndedVanished || r.Name != "arbor-live-one" {
		t.Errorf("second conversation's record = %+v, want arbor-live-one vanished", r)
	}
}
