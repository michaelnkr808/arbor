package app

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func TestPipelinePickUpLineFitsOneLineAt80Columns(t *testing.T) {
	sc := swapScene(t)
	m := sc.m
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m.View()
	flowTeamBox(t, m, "sleepy")
	press(m, "s")
	press(m, "k")
	if m.pipe.pick == "" {
		t.Fatalf("s did not pick up sleepy: %q", m.notice)
	}
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if !strings.HasPrefix(last, "Esc put it back") || !strings.Contains(last, "↵ swap") {
		t.Errorf("the pick-up line at 80 columns is %q, above it %q", last, lines[len(lines)-2])
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > 80 {
			t.Errorf("a line is wider than 80 columns: %q", l)
		}
	}
}

func TestPipelineMarksTheTargetAndHidesAgentKeysWhileCarrying(t *testing.T) {
	m := swapScene(t).m
	press(m, "s")
	press(m, "k")
	s := ansi.Strip(oneScreenText(m))
	target := m.pipe.boxName
	if target == "" || target == "sleepy" || !strings.Contains(s, "» "+target) && !strings.Contains(s, "» ○ "+target) && !strings.Contains(s, "» ● "+target) {
		t.Errorf("the box to swap with (%q) is not marked:\n%s", target, s)
	}
	for _, w := range []string{"↵ open", "r reply", "A answer"} {
		if strings.Contains(s, w) {
			t.Errorf("%q is offered while a box is picked up:\n%s", w, s)
		}
	}
}

func TestPipelineFooterOffersSAndZeroOnlyWhereTheyWork(t *testing.T) {
	m := swapScene(t).m
	m.notice = ""
	foot := func() string { return ansi.Strip(m.View()) }
	if f := foot(); !strings.Contains(f, "s swap places") || strings.Contains(f, "0 automatic order") {
		t.Errorf("on sleepy with nothing saved the footer is:\n%s", f)
	}
	flowTeamBox(t, m, "bg-one")
	m.notice = ""
	if f := foot(); strings.Contains(f, "s swap places") {
		t.Errorf("on the lead the footer offers s:\n%s", f)
	}
	flowTeamBox(t, m, "sleepy")
	for _, k := range []string{"s", "k", "s"} {
		press(m, k)
	}
	m.notice = ""
	if f := foot(); !strings.Contains(f, "0 automatic order") {
		t.Errorf("after a swap the footer does not offer 0:\n%s", f)
	}
}

func TestPipelineZeroResetsAnOrderAnotherWindowSaved(t *testing.T) {
	sc := swapScene(t)
	m := sc.m
	group := swapGroup(t, m)
	other := slices.Clone(group)
	slices.Reverse(other)
	var keys []string
	for _, name := range other {
		keys = append(keys, "name:"+name)
	}
	if _, err := m.ws.UpdatePipelineOrder(sc.a.ID, func([]string) []string { return keys }); err != nil {
		t.Fatal(err)
	}
	press(m, "0")
	if saved, err := m.ws.ReadPipelineOrder(sc.a.ID); err != nil || len(saved) != 0 {
		t.Errorf("0 left the other window's order on disk: %v, %v (notice %q)", saved, err, m.notice)
	}
	m.pipe.order = nil
	if got := swapGroup(t, m); !slices.Equal(got, group) {
		t.Errorf("after 0 the order is %v, want %v", got, group)
	}
}

func orderTeam(project pipeline.Project, ids map[string]string, running map[string]bool) pipeline.Team {
	t := pipeline.Team{Project: project}
	t.Nodes = append(t.Nodes,
		pipeline.TeamNode{ID: pipeline.YouID, Kind: pipeline.NodeYou, Name: "you"},
		pipeline.TeamNode{ID: "claude:lead", Kind: pipeline.NodeLead, Name: "lead", Owner: pipeline.YouID, Running: true})
	for _, name := range []string{"alpha", "beta", "gamma"} {
		n := pipeline.TeamNode{ID: ids[name], Kind: pipeline.NodeSpecialist, Name: name, Owner: "claude:lead", Running: running[name]}
		if !running[name] {
			n.ID = "\x00spec:" + name
		}
		t.Nodes = append(t.Nodes, n)
	}
	return t
}

func orderNames(t pipeline.Team) []string {
	var out []string
	for _, n := range t.Nodes {
		if pipeline.Swappable(n) {
			out = append(out, n.Name)
		}
	}
	return out
}

func TestPipelineOrderIsSharedByWindowsThatKnowAgentsByOtherIDs(t *testing.T) {
	sc := swapScene(t)
	m := sc.m
	project := pipeline.Project{ID: sc.a.ID}
	all := map[string]bool{"alpha": true, "beta": true, "gamma": true}
	short := orderTeam(project, map[string]string{"alpha": "claude:aaaa1111", "beta": "claude:bbbb2222", "gamma": "claude:cccc3333"}, all)
	term := orderTeam(project, map[string]string{"alpha": "claude:term-0a0a", "beta": "claude:term-0b0b", "gamma": "claude:term-0c0c"}, all)
	swap := func(a, b string) func([]string) []string {
		return func(g []string) []string {
			i, j := slices.Index(g, a), slices.Index(g, b)
			g[i], g[j] = g[j], g[i]
			return g
		}
	}
	if err := m.pipelineSaveOrder(short, "claude:aaaa1111", swap("claude:aaaa1111", "claude:cccc3333")); err != nil {
		t.Fatal(err)
	}
	m.pipe.order = nil
	if got := orderNames(m.pipelineOrdered(term)); !slices.Equal(got, []string{"gamma", "beta", "alpha"}) {
		t.Fatalf("the other window reads %v, want gamma beta alpha", got)
	}
	if err := m.pipelineSaveOrder(term, "claude:term-0b0b", swap("claude:term-0b0b", "claude:term-0a0a")); err != nil {
		t.Fatal(err)
	}
	m.pipe.order = nil
	if got := orderNames(m.pipelineOrdered(short)); !slices.Equal(got, []string{"gamma", "alpha", "beta"}) {
		t.Errorf("the first window reads %v after the second swapped, want gamma alpha beta", got)
	}
	saved, _ := m.ws.ReadPipelineOrder(sc.a.ID)
	for _, k := range saved {
		if strings.Contains(k, "claude:") {
			t.Errorf("the saved order holds a window's own id: %v", saved)
		}
	}
}

func TestPipelineASpecialistKeepsItsPlaceWhenItStopsOrStarts(t *testing.T) {
	sc := swapScene(t)
	m := sc.m
	project := pipeline.Project{ID: sc.a.ID}
	ids := map[string]string{"alpha": "claude:aaaa1111", "beta": "claude:bbbb2222", "gamma": "claude:cccc3333"}
	up := orderTeam(project, ids, map[string]bool{"alpha": true, "beta": true, "gamma": true})
	if err := m.pipelineSaveOrder(up, ids["alpha"], func(g []string) []string {
		g[0], g[2] = g[2], g[0]
		return g
	}); err != nil {
		t.Fatal(err)
	}
	want := []string{"gamma", "beta", "alpha"}
	stopped := orderTeam(project, ids, map[string]bool{"beta": true})
	if got := orderNames(m.pipelineOrdered(stopped)); !slices.Equal(got, want) {
		t.Errorf("with alpha and gamma stopped the order is %v, want %v", got, want)
	}
	ids["gamma"] = "claude:term-restarted"
	again := orderTeam(project, ids, map[string]bool{"alpha": true, "beta": true, "gamma": true})
	if got := orderNames(m.pipelineOrdered(again)); !slices.Equal(got, want) {
		t.Errorf("after gamma restarted under a new id the order is %v, want %v", got, want)
	}
}

func TestPipelineOldOrderKeyedByIDReadsAsNoOrder(t *testing.T) {
	sc := swapScene(t)
	m := sc.m
	project := pipeline.Project{ID: sc.a.ID}
	ids := map[string]string{"alpha": "claude:aaaa1111", "beta": "claude:bbbb2222", "gamma": "claude:cccc3333"}
	team := orderTeam(project, ids, map[string]bool{"alpha": true, "beta": true, "gamma": true})
	if _, err := m.ws.UpdatePipelineOrder(sc.a.ID, func([]string) []string {
		return []string{"agent:claude:cccc3333", "agent:claude:bbbb2222", "agent:claude:aaaa1111"}
	}); err != nil {
		t.Fatal(err)
	}
	m.pipe.order = nil
	if got := orderNames(m.pipelineOrdered(team)); !slices.Equal(got, []string{"alpha", "beta", "gamma"}) {
		t.Errorf("an order keyed the old way moved the boxes: %v", got)
	}
}
