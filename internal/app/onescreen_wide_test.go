package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheDefaultListStopsGrowingOnAWideWindow(t *testing.T) {
	e := newDiffEnv(t)
	oneOnAt(e.m, 220, 60)
	e.m.one.pct = keys.DefaultListWidth
	if got := e.m.oneListOuter(); got > oneListMostCols+2 {
		t.Errorf("the list is %d wide at 220 columns", got)
	}
	oneOnAt(e.m, 120, 40)
	if got := e.m.oneListOuter(); got != 120*35/100 {
		t.Errorf("the list is %d wide at 120 columns, want 35%%", got)
	}
	e.m.one.pct = 50
	oneOnAt(e.m, 220, 60)
	if got := e.m.oneListOuter(); got != 220*50/100 {
		t.Errorf("a share the owner chose was changed: %d", got)
	}
}

func TestAStartingRowKeepsItsProgramMark(t *testing.T) {
	r := agentsview.Row{Key: "tmux:calm-heron", TmuxName: "calm-heron"}
	if b := oneProgramOf(r); b.Mark != programs.ByID(programs.IDClaudeCode).Mark || b.Mark == "" {
		t.Errorf("a starting row has program mark %+v", b)
	}
}

func TestAnOwnerChosenDefaultWidthIsKeptOnAWideWindow(t *testing.T) {
	e := newDiffEnv(t)
	oneOnAt(e.m, 220, 60)
	e.m.one.pct = keys.DefaultListWidth
	e.m.one.chosen = true
	if got := e.m.oneListOuter(); got != 220*keys.DefaultListWidth/100 {
		t.Errorf("a width the owner chose was capped: %d", got)
	}
}

func TestAStartingRowShowsTheMarkOfItsProgram(t *testing.T) {
	for _, id := range []string{programs.IDCodex, programs.IDClaudeCode, programs.IDAntigravity, programs.IDGrok, programs.IDMuse} {
		k := programs.ByID(id)
		r := agentsview.Row{Key: "tmux:calm-heron", TmuxName: "calm-heron", StartProgram: k.Program}
		if b := oneProgramOf(r); b.ID != id || b.Mark != k.Mark {
			t.Errorf("%s start row has program mark %+v", id, b)
		}
	}
}
