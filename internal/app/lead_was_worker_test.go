package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

func TestALeadThatWasAWorkerIsDrawnFirstAndPinnedWhenItAsks(t *testing.T) {
	e := specialistScene(t, true)
	m := e.m
	if err := m.ws.AddWorker(e.a.ID, "solo", "boss"); err != nil {
		t.Fatal(err)
	}
	e.poll(t)
	m.agents.Inner().CrewOpen = map[string]bool{"claude:ag000010": true}
	selectAgent(t, m, "solo")
	command(m, "lead")
	press(m, "y")
	if p, _, _ := m.ws.ProjectByID(e.a.ID); p.Lead != "solo" || !p.IsSpecialist("boss") {
		t.Fatalf("after y: %+v, notice %q", p, m.notice)
	}
	e.listing(working("ag000010", "boss", e.a.Path), working("ag000011", "lit", e.a.Path), working("ag000012", "rev", e.a.Path), blocked("ag000013", "solo", e.a.Path))
	e.poll(t)
	for _, open := range []bool{false, true} {
		m.agents.Inner().CrewOpen = map[string]bool{"claude:ag000010": open}
		m.View()
		if r := drawnRow(t, m, "solo"); r.Depth != 0 || !r.Lead {
			t.Errorf("open %v: the lead is drawn %+v", open, r)
		}
		for _, name := range []string{"boss", "lit", "rev"} {
			if r := drawnRow(t, m, name); r.Depth != 1 || !r.Specialist {
				t.Errorf("open %v, %s: depth %d specialist %v", open, name, r.Depth, r.Specialist)
			}
		}
		pinned := 0
		for _, l := range m.oneLines() {
			if l.pinned && l.row.Name == "solo" && l.row.Lead {
				pinned++
			}
		}
		if pinned != 1 {
			t.Errorf("open %v: the asking lead is pinned %d times", open, pinned)
		}
	}
}

func TestAtTheUsualWidthAPlainAgentsUnknownProgramStillShows(t *testing.T) {
	p := newPauseEnv(t)
	p.node("solo").AgentRuntime = "zzz"
	p.pauseOf(t, "solo")
	p.m.showViewRaw(common.ViewAgents)
	p.m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	line := lineWith(projectLines(oneScreenText(p.m)), "solo")
	if !strings.Contains(line, "└") || !strings.Contains(line, "solo zzz · unknown") || !strings.HasSuffix(line, "paused") {
		t.Errorf("line %q", line)
	}
}
