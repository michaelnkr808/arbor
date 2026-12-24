package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
)

func TestAMachinesListSaysWhyClaudeCodesAgentsAreMissing(t *testing.T) {
	sc := newKeyScene(t)
	m := sc.m
	goView(m, common.ViewAgents)
	const note = "Claude Code's running agents couldn't be read"
	withStatuses(m, connectedTo("studio",
		machines.Row{ID: "note:unread:claude", Header: true, Dim: true, Name: note + ": not signed in"},
		machines.Row{ID: "head:p1", Project: "far", Heading: true, Header: true, Name: "far", Fold: "▼"},
		machines.Row{ID: "codex:cx", Project: "far", Runtime: "codex", Pane: "%1", Name: "cx", State: "idle"}))
	noted, agent := false, false
	for _, r := range m.agents.AgentRows() {
		if strings.Contains(r.Name, note) {
			noted = r.Header && r.Dim
		}
		agent = agent || r.Name == "cx"
	}
	if !noted || !agent {
		t.Errorf("noted %v, agent %v", noted, agent)
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Claude Code's") || !strings.Contains(view, "not signed in") {
		t.Errorf("not on screen:\n%s", view)
	}
}
