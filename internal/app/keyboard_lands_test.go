package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func showOneBeside(t *testing.T) *guardScene {
	t.Helper()
	g := newGuardScene(t, false)
	g.side.origins = nil
	g.pointAgents(t, "arbor-live-one", func(r agentsview.Row) bool { return r.Name == "arbor-live-one" })
	g.m.View()
	pressDrawn(g.m, "enter")
	if !g.m.agents.IsShown() || !slices.Contains(g.side.calls, "focus") {
		t.Fatalf("Enter on one: shown %v, calls %v; want it shown with the keys in it", g.m.agents.IsShown(), g.side.calls)
	}
	return g
}

func TestEscFromTheKeyPageKeepsTheKeysOnTheList(t *testing.T) {
	g := showOneBeside(t)
	m := g.m
	pressDrawn(m, "?")
	if !m.helpOpen || m.agents.IsShown() {
		t.Fatalf("? with an agent shown: key page %v, shown %v", m.helpOpen, m.agents.IsShown())
	}
	g.side.calls = nil
	pressDrawn(m, "esc")
	if m.helpOpen || !m.agents.IsShown() {
		t.Fatalf("Esc on the key page: key page %v, shown %v; want the agent back beside the list", m.helpOpen, m.agents.IsShown())
	}
	if slices.Contains(g.side.calls, "focus") {
		t.Errorf("Esc on the key page moved the keys into the agent (calls %v); they belong on the list where ? was pressed", g.side.calls)
	}
	if strings.HasSuffix(m.notice, listBackSuffix) {
		t.Errorf("the footer says %q, but the keys are on the list", m.notice)
	}
}
