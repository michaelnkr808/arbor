package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestASkipRowIsDrawnWithItsTag(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	pickAgent(t, e.m, "Lead (skip permissions)")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "keen"))
	_, next := e.m.Update(started)
	e.setSessions("keen")
	feed(e.m, next)
	goView(e.m, common.ViewAgents)
	if screen := ansi.Strip(e.m.oneDraw()); !strings.Contains(screen, "keen skip") {
		t.Errorf("the starting row has no tag:\n%s", screen)
	}
	e.hostInTmux("keen", 400, 500)
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "working", "busy"))
	e.poll(t)
	if screen := ansi.Strip(e.m.oneDraw()); !strings.Contains(screen, "keen skip") {
		t.Errorf("the listed row has no tag:\n%s", screen)
	}
}

func TestAnotherMachinesSkipRowCarriesTheTag(t *testing.T) {
	e := newDeskEnv(t)
	row := agentsview.Row{Key: "remote:far:one", Remote: &agentsview.RemoteRef{Machine: "far", ID: "one"}}
	row.AgentRow = ui.AgentRow{Name: "one", Tag: "skip", State: "idle"}
	head := agentsview.Row{Head: true, Key: "machine:far", Remote: &agentsview.RemoteRef{Machine: "far"}}
	lines := e.m.oneMachineLines(head, []agentsview.Row{row}, func(agentsview.Row) string { return "" }, func(agentsview.Row) (string, string) { return "", "" })
	if got := lines[len(lines)-1].row.Tag; got != "skip" {
		t.Errorf("tag = %q, want skip", got)
	}
}
