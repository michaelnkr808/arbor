package pipeline

import (
	"slices"
	"testing"
)

func layoutTeam() Team {
	return Team{Nodes: []TeamNode{
		{ID: YouID, Kind: NodeYou},
		{ID: "lead", Kind: NodeLead, Owner: YouID},
		{ID: "w1", Kind: NodeWorker, Owner: "lead"},
		{ID: "specA", Kind: NodeSpecialist, Owner: "lead"},
		{ID: "a1", Kind: NodeWorker, Owner: "specA"},
		{ID: "a2", Kind: NodeWorker, Owner: "specA"},
		{ID: "specB", Kind: NodeSpecialist, Owner: "lead"},
		{ID: StepID(InReview), Kind: NodeStep},
	}}
}

func layoutIDs(t Team) []string {
	var out []string
	for _, n := range t.Nodes {
		out = append(out, n.ID)
	}
	return out
}

func TestOrderedMovesWholeLanesAndPutsNewBoxesLast(t *testing.T) {
	team := layoutTeam()
	if got := layoutIDs(team.Ordered(nil)); !slices.Equal(got, layoutIDs(team)) {
		t.Errorf("no order changed the team: %v", got)
	}
	got := layoutIDs(team.Ordered([]string{"specB", "a2", "specA", "gone"}))
	want := []string{YouID, "lead", "specB", "specA", "a2", "a1", "w1", StepID(InReview)}
	if !slices.Equal(got, want) {
		t.Errorf("ordered %v, want %v", got, want)
	}
}

func TestGroupIsTheBoxesThatCanSwapWithIt(t *testing.T) {
	team := layoutTeam()
	if g := team.Group("specA"); !slices.Equal(g, []string{"w1", "specA", "specB"}) {
		t.Errorf("specA's group %v", g)
	}
	if g := team.Group("a1"); !slices.Equal(g, []string{"a1", "a2"}) {
		t.Errorf("a1's group %v", g)
	}
	for _, id := range []string{YouID, "lead", StepID(InReview), "nobody"} {
		if g := team.Group(id); g != nil {
			t.Errorf("%q swaps with %v", id, g)
		}
	}
}
