package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestListZeroPutsTheGroupBackOnThePipelinePageToo(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	list, boxes := listNames(m, sc.a.ID), boxNames(m, anyBox)
	if !slices.Contains(boxes, "sleepy") || slices.Contains(list, "sleepy") {
		t.Fatalf("sleepy is to stand on the Pipeline page alone: list %v, boxes %v", list, boxes)
	}
	sc.onRow(t, list[len(list)-1])
	for _, k := range []string{"s", "k", "enter", "s", "0"} {
		press(m, k)
	}
	if got := listNames(m, sc.a.ID); !slices.Equal(got, list) {
		t.Errorf("the list shows %v, want %v (notice %q)", got, list, m.notice)
	}
	if got := boxNames(m, anyBox); !slices.Equal(got, boxes) {
		t.Errorf("the Pipeline page shows %v, want %v (notice %q)", got, boxes, m.notice)
	}
	if saved, err := m.ws.ReadPipelineOrder(sc.a.ID); err != nil || len(saved) != 0 {
		t.Errorf("still saved: %v, %v", saved, err)
	}
	press(m, "s")
	press(m, "0")
	if !strings.Contains(m.notice, "automatic order already") {
		t.Errorf("a second 0 says %q", m.notice)
	}
}

func TestListZeroLeavesTheOtherGroupsInBothPlaces(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	sc.openCrews(t)
	agents, agentBoxes := listNames(m, sc.a.ID), boxNames(m, agentBox)
	sc.onWorker(t, "ag000001", "second")
	for _, k := range []string{"s", "k", "enter"} {
		press(m, k)
	}
	workers := []string{"second", "first"}
	sc.onRow(t, agents[len(agents)-1])
	for _, k := range []string{"s", "k", "enter"} {
		press(m, k)
	}
	swappedAgents, swappedBoxes := listNames(m, sc.a.ID), boxNames(m, agentBox)
	if slices.Equal(swappedAgents, agents) || !slices.Equal(crewNames(m, "ag000001"), workers) {
		t.Fatalf("no two swaps: %v, %v", swappedAgents, crewNames(m, "ag000001"))
	}
	for _, k := range []string{"s", "0"} {
		press(m, k)
	}
	if got := listNames(m, sc.a.ID); !slices.Equal(got, agents) {
		t.Errorf("after 0 on an agent the list shows %v, want %v", got, agents)
	}
	if got := boxNames(m, anyBox); !slices.Equal(got, append(slices.Clone(workers), agentBoxes...)) {
		t.Errorf("after 0 on an agent the Pipeline page shows %v, want %v then %v", got, workers, agentBoxes)
	}
	if got := crewNames(m, "ag000001"); !slices.Equal(got, workers) {
		t.Errorf("0 on an agent moved the lead's workers: %v", got)
	}
	for _, k := range []string{"s", "k", "enter"} {
		press(m, k)
	}
	sc.onWorker(t, "ag000001", "second")
	for _, k := range []string{"s", "0"} {
		press(m, k)
	}
	if got := crewNames(m, "ag000001"); !slices.Equal(got, []string{"first", "second"}) {
		t.Errorf("after 0 on a worker: %v (notice %q)", got, m.notice)
	}
	if got := boxNames(m, workerBox); !slices.Equal(got, []string{"first", "second"}) {
		t.Errorf("after 0 on a worker the Pipeline page shows %v", got)
	}
	if got := listNames(m, sc.a.ID); !slices.Equal(got, swappedAgents) {
		t.Errorf("0 on a worker moved the agents: %v, want %v", got, swappedAgents)
	}
	if got := boxNames(m, agentBox); !slices.Equal(got, swappedBoxes) {
		t.Errorf("0 on a worker moved the agents' boxes: %v, want %v", got, swappedBoxes)
	}
}

func pageProjects(m *Model) []string {
	m.openSwitcher()
	var out []string
	for _, p := range m.switcher.projects {
		if p.ID != workspace.PersonalID {
			out = append(out, p.Name)
		}
	}
	m.switcher = nil
	return out
}

func TestZeroOnAProjectLeavesTheProjectsInsideAnotherOneAlone(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	inside := map[string]string{"c1": filepath.Join(sc.b.Path, "one"), "c2": filepath.Join(sc.b.Path, "two"), "zz": realDir(t)}
	sessions := []fakeSession{working("ag000001", "bg-one", sc.a.Path), working("ag000031", "in-b", sc.b.Path)}
	ids := map[string]string{"aa": sc.a.ID, "mm": sc.b.ID}
	for i, name := range []string{"c1", "c2", "zz"} {
		if err := os.MkdirAll(inside[name], 0o755); err != nil {
			t.Fatal(err)
		}
		p, err := m.ws.AddProject(inside[name])
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = p.ID
		sessions = append(sessions, working(fmt.Sprintf("ag00004%d", i), "in-"+name, p.Path))
	}
	for name, id := range ids {
		if err := m.ws.RenameProject(id, name); err != nil {
			t.Fatal(err)
		}
	}
	sc.listing(sessions...)
	for range 4 {
		sc.poll(t)
	}
	heads := func() []string {
		var out []string
		for _, id := range headNames(m) {
			for name, is := range ids {
				if is == id {
					out = append(out, name)
				}
			}
		}
		return out
	}
	do := func(name string, keys ...string) {
		sc.pointAgents(t, name, func(r agentsview.Row) bool { return r.Head && r.ProjectID == ids[name] })
		m.View()
		for _, k := range keys {
			press(m, k)
		}
	}
	see := func(when string, list, page []string) {
		t.Helper()
		if got := heads(); !slices.Equal(got, list) {
			t.Errorf("%s the list shows %v, want %v (notice %q)", when, got, list, m.notice)
		}
		if got := pageProjects(m); !slices.Equal(got, page) {
			t.Errorf("%s the Projects page shows %v, want %v", when, got, page)
		}
	}
	see("at first", []string{"aa", "mm", "c1", "c2", "zz"}, []string{"aa", "c1", "c2", "mm", "zz"})
	do("c2", "s", "k", "enter")
	see("after a swap inside mm", []string{"aa", "mm", "c2", "c1", "zz"}, []string{"aa", "c2", "c1", "mm", "zz"})
	do("zz", "s", "k", "enter")
	see("after a swap at the top", []string{"aa", "zz", "mm", "c2", "c1"}, []string{"aa", "c2", "c1", "zz", "mm"})
	do("zz", "s", "0")
	see("after 0 at the top", []string{"aa", "mm", "c2", "c1", "zz"}, []string{"aa", "c2", "c1", "mm", "zz"})
	do("zz", "s", "0")
	if !strings.Contains(m.notice, "automatic order already") {
		t.Errorf("a second 0 says %q", m.notice)
	}
	do("c1", "s", "0")
	see("after 0 inside mm", []string{"aa", "mm", "c1", "c2", "zz"}, []string{"aa", "c1", "c2", "mm", "zz"})
	if saved, err := m.ws.ReadProjectOrder(); err != nil || len(saved) != 0 {
		t.Errorf("still saved: %v, %v", saved, err)
	}
}

func TestPastedTextWithSInItSavesNoOrder(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	pastes := []tea.KeyMsg{burst("sks"), burst("sk\n"), {Type: tea.KeyRunes, Runes: []rune("s"), Paste: true}}
	places := map[string]func(){
		"an agent": func() { sc.onRow(t, "needy") },
		"a project": func() {
			sc.pointAgents(t, "heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == sc.b.ID })
			m.View()
		},
		"picked up": func() { sc.onRow(t, "needy"); press(m, "s"); press(m, "j") },
		"a worker":  func() { sc.openCrews(t); sc.onWorker(t, "ag000001", "second") },
	}
	for where, stand := range places {
		for _, k := range pastes {
			stand()
			send(m, k)
			m.Update(burstFlushMsg{seq: m.burstGroup.seq})
			if strings.Contains(m.notice, "order saved") {
				t.Errorf("%s, %q pasted: %q", where, k.String(), m.notice)
			}
			for m.listPicked() {
				press(m, "esc")
			}
			for _, path := range []string{m.ws.PipelineLayoutPath(sc.a.ID), m.ws.ProjectOrderPath()} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("%s, %q pasted: an order was saved: %v", where, k.String(), err)
				}
			}
		}
	}
}
