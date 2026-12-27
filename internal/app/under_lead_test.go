package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func drawnRow(t *testing.T, m *Model, name string) ui.OneRow {
	t.Helper()
	for _, l := range m.oneLines() {
		if l.row.Kind == ui.OneAgent && l.row.Name == name && !l.pinned {
			return l.row
		}
	}
	t.Fatalf("%s is not drawn", name)
	return ui.OneRow{}
}

func ledScene(t *testing.T) *deskEnv {
	t.Helper()
	e := specialistScene(t, true)
	codex := programs.ByID(programs.IDCodex)
	e.m.agents.Inner().CodexPanes = []agentsview.CodexPane{{Name: "cx", State: agentsview.CodexIdle, PaneID: "%77", Path: e.a.Path, Runtime: codex.Runtime, ProjectID: e.a.ID, ProjectName: e.a.Name, Found: true}}
	e.m.View()
	return e
}

func TestTheScreenDrawsEveryoneUnderTheLeadAndMarksSpecialists(t *testing.T) {
	m := ledScene(t).m
	for _, width := range []int{80, 120, 160} {
		m.Update(windowSize(width, 40))
		m.View()
		for name, want := range map[string]struct {
			depth            int
			lead, specialist bool
		}{"boss": {0, true, false}, "lit": {1, false, true}, "rev": {1, false, true}, "solo": {1, false, false}, "cx": {1, false, false}} {
			r := drawnRow(t, m, name)
			if r.Depth != want.depth || r.Lead != want.lead || r.Specialist != want.specialist {
				t.Errorf("%d wide, %s: depth %d lead %v specialist %v", width, name, r.Depth, r.Lead, r.Specialist)
			}
		}
		lines := projectLines(oneScreenText(m))
		for name, want := range map[string]string{"lit": "lit ◇", "rev": "rev ◇"} {
			if l := lineWith(lines, name); !strings.Contains(l, want) {
				t.Errorf("%d wide: %q lacks %q", width, l, want)
			}
		}
		for _, name := range []string{"solo", "cx"} {
			if l := lineWith(lines, name); strings.Contains(l, "◇") || !strings.ContainsAny(l, "├└") {
				t.Errorf("%d wide: %q", width, l)
			}
		}
	}
}

func TestClicksAndLettersReachTheAgentsUnderTheLead(t *testing.T) {
	m := ledScene(t).m
	m.Update(windowSize(120, 40))
	m.View()
	for _, name := range []string{"cx", "solo", "rev", "lit", "boss"} {
		x, y := cellOf(t, m, " "+name+" ")
		leftClick(m, x+1, y)
		if got := cursorName(t, m); got != name {
			t.Errorf("a click on %s went to %s", name, got)
		}
	}
	seen := map[string]string{}
	for _, name := range []string{"boss", "lit", "rev", "solo", "cx"} {
		letter := drawnRow(t, m, name).Letter
		if letter == "" {
			continue
		}
		if other := seen[letter]; other != "" {
			t.Errorf("%s and %s share %s", name, other, letter)
		}
		seen[letter] = name
	}
	selectAgent(t, m, "boss")
	var order []string
	for i := 0; i < 12; i++ {
		row, _ := m.agents.CursorRow()
		if !row.WorkersGroup && !row.Head && row.ProjectID != "" {
			order = append(order, row.Name)
		}
		press(m, "j")
	}
	if got := strings.Join(order, " "); !strings.HasPrefix(got, "boss lit rev solo cx") {
		t.Errorf("j goes %s", got)
	}
}

func TestTakingTheMarkOffOnTheScreenKeepsTheAgentUnderTheLead(t *testing.T) {
	m := ledScene(t).m
	selectAgent(t, m, "rev")
	command(m, "specialist")
	if r := drawnRow(t, m, "rev"); r.Specialist || r.Depth != 1 {
		t.Errorf("off: %+v", r)
	}
	command(m, "specialist")
	if r := drawnRow(t, m, "rev"); !r.Specialist || r.Depth != 1 {
		t.Errorf("on again: %+v", r)
	}
	selectAgent(t, m, "boss")
	command(m, "lead")
	press(m, "y")
	for _, name := range []string{"boss", "lit", "rev", "solo", "cx"} {
		if r := drawnRow(t, m, name); r.Depth != 0 || r.Lead || r.Specialist {
			t.Errorf("no lead, %s: %+v", name, r)
		}
	}
}

func TestTheHelpPageSaysWhatThePositionMarksMean(t *testing.T) {
	m := ledScene(t).m
	if got := ansi.Strip(m.helpFor().Legend); !strings.Contains(got, "◆ lead  ◇ specialist") {
		t.Errorf("legend %q", got)
	}
}

func TestAnotherComputersAgentsSitUnderTheirLead(t *testing.T) {
	g := newGuardScene(t, false)
	m := g.m
	row := func(name, indent string, crew bool) machines.Row {
		r := machines.Row{ID: "claude:" + name, Project: "far", Runtime: "claude", Pane: "%410", Name: name, Indent: indent, State: "idle", CrewWorker: crew}
		if crew {
			r.ID, r.State = "worker:"+name, "running"
		}
		return r
	}
	withStatuses(m, connectedTo("studio",
		machines.Row{ID: "head:p1", Project: "far", Heading: true, Header: true, Name: "far"},
		row("fboss", "", false), row("fb-crew", "  ↳ ", true),
		row("fspec", "  ", false), row("fs-crew", "    ↳ ", true), row("fs-worker", "    ", false),
		row("fplain", "  ", false)))
	m.Update(windowSize(140, 50))
	m.View()
	for _, key := range []string{"fboss", "fspec"} {
		for _, r := range m.agents.AgentRows() {
			if r.Remote != nil && r.Remote.Fold == "workers" && r.Remote.ID == "workers:claude:"+key {
				m.agents.PointAgentsAt(r.Key)
				press(m, " ")
			}
		}
	}
	for name, depth := range map[string]int{"fboss": 1, "fb-crew": 2, "fspec": 2, "fs-crew": 3, "fs-worker": 3, "fplain": 2} {
		if r := drawnRow(t, m, name); r.Depth != depth {
			t.Errorf("%s: depth %d, want %d", name, r.Depth, depth)
		}
	}
}
