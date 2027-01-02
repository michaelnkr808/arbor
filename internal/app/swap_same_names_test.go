package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func boxNames(m *Model, keep func(pipeline.TeamNode) bool) []string {
	team, _, _, _ := m.pipelineTeam()
	var out []string
	for _, n := range team.Nodes {
		if pipeline.Swappable(n) && keep(n) {
			out = append(out, n.Name)
		}
	}
	return out
}

func workerBox(n pipeline.TeamNode) bool { return n.Kind == pipeline.NodeWorker }

func agentBox(n pipeline.TeamNode) bool { return n.Kind != pipeline.NodeWorker }

func anyBox(pipeline.TeamNode) bool { return true }

func (sc *keyScene) openCrews(t *testing.T) {
	t.Helper()
	in := sc.m.agents.Inner()
	in.CrewOpen = map[string]bool{}
	for _, r := range sc.m.agents.AgentRows() {
		if r.Name == "bg-one" || r.Name == "needy" {
			in.CrewOpen[r.Key] = true
		}
	}
	sc.m.View()
}

func crewNames(m *Model, lead string) []string {
	var out []string
	for _, r := range m.agents.AgentRows() {
		if r.Worker && r.LeadID == lead {
			out = append(out, r.Name)
		}
	}
	return out
}

func (sc *keyScene) onWorker(t *testing.T, lead, name string) {
	t.Helper()
	sc.pointAgents(t, name, func(r agentsview.Row) bool { return r.Worker && r.LeadID == lead && r.Name == name })
	sc.m.one.onPinned = false
	sc.m.View()
}

func twinCrews(sc *keyScene, t *testing.T) {
	t.Helper()
	in := sc.m.agents.Inner()
	crew := in.Crews["ag000001"]
	crew.Workers = slices.Clone(crew.Workers)
	for i := range crew.Workers {
		crew.Workers[i].ID = "twin" + crew.Workers[i].ID
	}
	in.Crews["ag000002"] = crew
	sc.openCrews(t)
}

func TestASwapTakesEffectWhenTwoStartersHaveWorkersOfTheSameNames(t *testing.T) {
	for _, lead := range []string{"ag000001", "ag000002"} {
		sc := listScene(t)
		m := sc.m
		twinCrews(sc, t)
		for i, want := range [][]string{{"second", "first"}, {"first", "second"}} {
			sc.onWorker(t, lead, want[1])
			press(m, "s")
			if row, _ := m.agents.CursorRow(); row.Name != want[1] || !m.listPicked() {
				t.Fatalf("%s: picked %q, %v (notice %q)", lead, row.Name, m.listPicked(), m.notice)
			}
			key := "k"
			if got := crewNames(m, lead); got[0] == want[1] {
				key = "j"
			}
			press(m, key)
			press(m, "enter")
			if got := crewNames(m, lead); !slices.Equal(got, want) || !strings.Contains(m.notice, "order saved") {
				t.Errorf("%s, swap %d in the list: %v, want %v (notice %q)", lead, i+1, got, want, m.notice)
			}
		}
		openPipelinePage(t, m)
		team, _, _, _ := m.pipelineTeam()
		at := slices.IndexFunc(team.Nodes, func(n pipeline.TeamNode) bool {
			owner, _ := team.Node(n.Owner)
			return n.Name == "first" && owner.Name == map[string]string{"ag000001": "bg-one", "ag000002": "needy"}[lead]
		})
		if at < 0 {
			t.Fatalf("%s: no box first", lead)
		}
		box := team.Nodes[at]
		m.pipe.box, m.pipe.boxName, m.pipe.boxAt = box.ID, box.Name, at
		m.View()
		for _, k := range []string{"s", "j", "enter"} {
			press(m, k)
		}
		if got := boxNames(m, func(n pipeline.TeamNode) bool { return workerBox(n) && n.Owner == box.Owner }); !slices.Equal(got, []string{"second", "first"}) {
			t.Errorf("%s, a swap on the Pipeline page: %v (notice %q)", lead, got, m.notice)
		}
	}
}

func TestASwapThatCannotShowIsNeverCalledSaved(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	in := m.agents.Inner()
	crew := in.Crews["ag000001"]
	crew.Workers = slices.Clone(crew.Workers)
	again := crew.Workers[0]
	again.ID = "again" + again.ID
	crew.Workers = slices.Insert(crew.Workers, 1, again)
	in.Crews["ag000001"] = crew
	sc.openCrews(t)
	before := crewNames(m, "ag000001")
	if !slices.Equal(before, []string{"first", "first", "second"}) {
		t.Fatalf("workers %v", before)
	}
	sc.onWorker(t, "ag000001", "second")
	for _, k := range []string{"s", "k", "enter"} {
		press(m, k)
	}
	if got := crewNames(m, "ag000001"); !slices.Equal(got, before) || strings.Contains(m.notice, "order saved") || !strings.Contains(m.notice, "kept by name") {
		t.Errorf("workers %v, notice %q", got, m.notice)
	}
}
