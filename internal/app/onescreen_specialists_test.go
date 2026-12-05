package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
)

// specialistScene is one project with a lead (boss, with two workers), two
// specialists (lit, with one worker, and rev) and a plain agent (solo). With
// withLead false the lead's session is not on the list (it is stopped).
func specialistScene(t *testing.T, withLead bool) *deskEnv {
	t.Helper()
	e := newDeskEnv(t)
	all := []fakeSession{
		working("ag000010", "boss", e.a.Path),
		working("ag000011", "lit", e.a.Path),
		working("ag000012", "rev", e.a.Path),
		working("ag000013", "solo", e.a.Path),
	}
	e.listing(all...)
	e.poll(t)
	m := e.m
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.showViewRaw(common.ViewAgents)
	selectAgent(t, m, "boss")
	command(m, "lead")
	for _, n := range []string{"lit", "rev"} {
		selectAgent(t, m, n)
		command(m, "specialist")
		if p, _, _ := m.ws.ProjectByID(e.a.ID); !p.IsSpecialist(n) {
			t.Fatalf("%s is not a specialist (notice %q)", n, m.notice)
		}
	}
	if !withLead {
		e.listing(all[1:]...)
		e.poll(t)
	}
	m.agents.Inner().Crews = map[string]crew.Lead{
		"ag000010": {Workers: []crew.Worker{
			{ID: "w1", Description: "first", AgentType: "general-purpose", SpawnDepth: 1},
			{ID: "w2", Description: "second", AgentType: "general-purpose", SpawnDepth: 1},
		}},
		"ag000011": {Workers: []crew.Worker{
			{ID: "w3", Description: "third", AgentType: "general-purpose", SpawnDepth: 1},
		}},
	}
	autoClock(m)
	m.agents.Inner().Folded = nil
	return e
}

// projectLines are the screen's list lines from the project heading down to the
// bottom of its block, with the right pane cut off, trailing blanks dropped.
func projectLines(screen string) []string {
	var out []string
	for _, l := range strings.Split(screen, "\n") {
		rest, ok := strings.CutPrefix(l, "│")
		if !ok {
			continue // the title and the bottom line
		}
		cell, _, _ := strings.Cut(rest, "│")
		out = append(out, strings.TrimRight(strings.ReplaceAll(cell, "▎", " "), " "))
	}
	return out
}

// indentOf is how many columns in the first line holding name starts its
// diamond, letter or tree mark: the leading spaces of the list cell.
func indentOf(t *testing.T, lines []string, name string) int {
	t.Helper()
	for _, l := range lines {
		if strings.Contains(l, name) {
			return len(l) - len(strings.TrimLeft(l, " "))
		}
	}
	t.Fatalf("no line with %q in:\n%s", name, strings.Join(lines, "\n"))
	return 0
}

func lineWith(lines []string, text string) string {
	for _, l := range lines {
		if strings.Contains(l, text) {
			return l
		}
	}
	return ""
}

// Under the lead the specialists are drawn one level in with the tree tee and
// corner, their workers one further, and the plain agent stays at the top.
func TestOneScreenSpecialistsHangUnderTheLead(t *testing.T) {
	e := specialistScene(t, true)
	screen := oneScreenText(e.m)
	checkOneGolden(t, "specialists_under_lead_120x30", screen)
	lines := projectLines(screen)
	boss, lit, rev, solo := lineWith(lines, "boss"), lineWith(lines, "lit"), lineWith(lines, "rev"), lineWith(lines, "solo")
	if !strings.Contains(boss, "◆") {
		t.Errorf("the lead lost its diamond: %q", boss)
	}
	if !strings.Contains(lit, "├") || !strings.Contains(rev, "└") {
		t.Errorf("specialists lack tree marks:\n%s\n%s", lit, rev)
	}
	if strings.Contains(solo, "├") || strings.Contains(solo, "└") {
		t.Errorf("the plain agent is nested: %q", solo)
	}
	order := func(name string) int {
		for i, l := range lines {
			if strings.Contains(l, name) {
				return i
			}
		}
		return -1
	}
	if !(order("boss") < order("lit") && order("lit") < order("rev") && order("rev") < order("solo")) {
		t.Errorf("order is not boss, lit, rev, solo:\n%s", screen)
	}
	// the lead's own workers line comes before its first specialist
	first := -1
	for i, l := range lines {
		if strings.Contains(l, "workers") {
			first = i
			break
		}
	}
	if first < order("boss") || first > order("lit") {
		t.Errorf("the lead's workers line is not between the lead and lit:\n%s", screen)
	}
	// lit's own workers line is deeper than lit's own mark column
	litWorkers := -1
	for i := order("lit") + 1; i < order("rev"); i++ {
		if strings.Contains(lines[i], "worker") {
			litWorkers = i
		}
	}
	if litWorkers < 0 {
		t.Fatalf("lit's workers line is not between lit and rev:\n%s", screen)
	}
	markCol := strings.IndexAny(lit, "├└")
	textCol := func(l string) int { return len(l) - len(strings.TrimLeft(l, " ▸▾│├└─")) }
	if textCol(lines[litWorkers]) <= markCol {
		t.Errorf("lit's workers are not one level deeper than lit:\n%s", screen)
	}
}

// With the lead's row off the list there is nothing to hang under: the
// specialists are drawn at the top level like everyone else.
func TestOneScreenSpecialistsStayTopLevelWithoutTheLead(t *testing.T) {
	e := specialistScene(t, false)
	screen := oneScreenText(e.m)
	checkOneGolden(t, "specialists_no_lead_120x30", screen)
	lines := projectLines(screen)
	for _, n := range []string{"lit", "rev", "solo"} {
		l := lineWith(lines, n)
		if l == "" || strings.Contains(l, "├") || strings.Contains(l, "└") {
			t.Errorf("%s is not at the top level: %q", n, l)
		}
	}
	if a, b := indentOf(t, lines, "lit"), indentOf(t, lines, "solo"); a != b {
		t.Errorf("lit starts at column %d, solo at %d", a, b)
	}
}
