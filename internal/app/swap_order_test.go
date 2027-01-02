package app

import (
	"fmt"
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func orderGroup(names ...string) []agentsview.OrderRow {
	var out []agentsview.OrderRow
	for _, n := range names {
		out = append(out, agentsview.OrderRow{Key: "id:" + n, Name: n, Names: []string{"name:" + n}})
	}
	return out
}

func swapKeys(a, b string) func([]string) []string {
	return func(ids []string) []string { return swapped(ids, "id:"+a, "id:"+b) }
}

func TestASwapKeepsThePlacesOfNamesOnlyTheOtherPlaceShows(t *testing.T) {
	here := [][]agentsview.OrderRow{orderGroup("a", "b", "c")}
	there := [][]agentsview.OrderRow{orderGroup("a", "x", "b", "y", "c")}
	old := []string{"name:gone", "name:y", "name:c", "name:x", "name:b", "name:a"}
	got := orderAfterSwap(old, here, there, "id:a", swapKeys("a", "c"))
	if want := []string{"name:gone", "name:y", "name:a", "name:x", "name:b", "name:c"}; !slices.Equal(got, want) {
		t.Errorf("saved %v, want %v", got, want)
	}
	got = orderAfterSwap(nil, here, there, "id:a", swapKeys("a", "b"))
	if want := []string{"name:b", "name:x", "name:a", "name:y", "name:c"}; !slices.Equal(got, want) {
		t.Errorf("the first swap saved %v, want %v", got, want)
	}
}

func TestASwapDropsOnlyNamesNobodyShowsPastTheLimit(t *testing.T) {
	var old []string
	for i := range swapOrderKeep {
		old = append(old, fmt.Sprintf("name:gone-%d", i))
	}
	old = append([]string{"name:x"}, old...)
	here := [][]agentsview.OrderRow{orderGroup("a", "b")}
	there := [][]agentsview.OrderRow{orderGroup("x", "z")}
	got := orderAfterSwap(old, here, there, "id:a", swapKeys("a", "b"))
	if len(got) != swapOrderKeep || got[0] != "name:x" || !slices.Equal(got[len(got)-2:], []string{"name:b", "name:a"}) {
		t.Errorf("%d names, first %q, last %v", len(got), got[0], got[len(got)-2:])
	}
}

func TestAProjectSwapsOnlyWithTheProjectsInTheSameParent(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	m.agents.Inner().Parents = map[string]string{sc.b.ID: sc.a.ID}
	sc.pointAgents(t, "heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == sc.b.ID })
	m.View()
	press(m, "s")
	if m.listPicked() || m.notice != sc.b.Name+" has no other project beside it to swap with" {
		t.Errorf("a project alone in its parent: picked %v, notice %q", m.listPicked(), m.notice)
	}
}

func TestASwapOnAnOrderFileOf017KeepsOneNameForEveryAgent(t *testing.T) {
	here := [][]agentsview.OrderRow{orderGroup("a", "b", "c")}
	here[0][1].Names = []string{"name:tmux-b", "name:b"}
	old := []string{"name:gone", "name:c", "name:b", "name:a"}
	got := orderAfterSwap(old, here, nil, "id:b", swapKeys("b", "a"))
	if want := []string{"name:gone", "name:c", "name:a", "name:b"}; !slices.Equal(got, want) {
		t.Errorf("saved %v, want %v", got, want)
	}
}
