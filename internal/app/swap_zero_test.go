package app

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func wholePage(m *Model) []string {
	m.openSwitcher()
	var out []string
	for _, p := range m.switcher.projects {
		out = append(out, p.ID)
	}
	m.switcher = nil
	return out
}

func TestZeroOnAProjectPutsPersonalBackOnTheProjectsPage(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	page, heads := wholePage(m), headNames(m)
	if !slices.Contains(page, workspace.PersonalID) {
		t.Fatalf("no Personal on the Projects page: %v", page)
	}
	sc.pointAgents(t, "heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == heads[0] })
	m.View()
	for _, k := range []string{"s", "j", "enter", "s", "0"} {
		press(m, k)
	}
	if got := wholePage(m); !slices.Equal(got, page) || !strings.Contains(m.notice, "automatic order") {
		t.Errorf("the Projects page shows %v, want %v (notice %q)", got, page, m.notice)
	}
	if saved, err := m.ws.ReadProjectOrder(); err != nil || len(saved) != 0 {
		t.Errorf("still saved: %v, %v", saved, err)
	}
}

func TestListZeroDropsTheNamesNobodyShows(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	sc.openCrews(t)
	if _, err := m.ws.UpdatePipelineOrder(sc.a.ID, func([]string) []string { return []string{"name:gone", "name:second", "name:first"} }); err != nil {
		t.Fatal(err)
	}
	if err := agentsview.OrdersOf(&m.agents).ReadAgentOrder(sc.a.ID); err != nil {
		t.Fatal(err)
	}
	agents := listNames(m, sc.a.ID)
	sc.onRow(t, agents[len(agents)-1])
	for _, k := range []string{"s", "k", "enter", "s", "0"} {
		press(m, k)
	}
	saved, err := m.ws.ReadPipelineOrder(sc.a.ID)
	if err != nil || !slices.Equal(saved, []string{"name:second", "name:first"}) {
		t.Errorf("saved after 0: %v, %v (notice %q)", saved, err, m.notice)
	}
	if got := listNames(m, sc.a.ID); !slices.Equal(got, agents) {
		t.Errorf("the list shows %v, want %v", got, agents)
	}
	if got := crewNames(m, "ag000001"); !slices.Equal(got, []string{"second", "first"}) {
		t.Errorf("0 moved the lead's workers: %v", got)
	}
}

func TestASecondZeroSavesNothingWhenPlacesHadToBeWritten(t *testing.T) {
	row := func(names ...string) []agentsview.OrderRow {
		out := orderGroup(names...)
		for i := range out {
			if strings.HasPrefix(names[i], "c") {
				out[i].Kind = "inside"
			}
		}
		return out
	}
	here := [][]agentsview.OrderRow{row("a", "p", "q"), row("c1", "c2"), row("z1", "z2")}
	there := [][]agentsview.OrderRow{row("a", "c1", "c2", "p", "q"), row("z1", "z2")}
	old := []string{"name:c2", "name:z1", "name:a", "name:q"}
	once := orderAfterReset(old, here, there, "id:a")
	if again := orderAfterReset(once, here, there, "id:a"); !slices.Equal(once, again) {
		t.Errorf("a second 0 saves %v, the first one %v", again, once)
	}
}

func TestARefusedSwapDoesNotWriteTheFile(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	in := m.agents.Inner()
	crew := in.Crews["ag000001"]
	again := crew.Workers[0]
	again.ID = "again" + again.ID
	crew.Workers = slices.Insert(slices.Clone(crew.Workers), 1, again)
	in.Crews["ag000001"] = crew
	sc.openCrews(t)
	sc.onWorker(t, "ag000001", "second")
	for _, k := range []string{"s", "k", "enter"} {
		press(m, k)
	}
	if !strings.Contains(m.notice, "kept by name") {
		t.Fatalf("the swap was not refused: %q", m.notice)
	}
	if _, err := os.Stat(m.ws.PipelineLayoutPath(sc.a.ID)); !os.IsNotExist(err) {
		t.Errorf("a refused swap wrote the file: %v", err)
	}
}
