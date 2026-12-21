package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func teamRowOf(lines []string, name string) int {
	for i, l := range lines {
		s := ansi.Strip(l)
		if strings.Contains(s, "╭") && strings.Contains(s, " "+name+" ") {
			return i
		}
	}
	return -1
}

func TestTeamSwappedLanesKeepTheirSlotsAndArrows(t *testing.T) {
	team := pipeline.BuildTeam(teamBusyFacts(teamNow))
	v := TeamView{Team: team, Now: teamNow, Status: teamStatus(teamNow)}
	before := RenderTeam(v, 180, 48)
	v.Team = team.Ordered([]string{"k-web", "k-tester", "k-auditor", "k-picker"})
	after := RenderTeam(v, 180, 48)
	if a, b := teamRowOf(before, "arbor-web-designer"), teamRowOf(after, "arbor-web-designer"); b < 0 || b >= a {
		t.Fatalf("the designer's box is on row %d, was %d", b, a)
	}
	if teamRowOf(after, "picker-grok-models") <= teamRowOf(after, "arbor-auditor") {
		t.Error("the picker did not go to the end of the lanes")
	}
	for _, l := range after {
		s := ansi.Strip(l)
		if strings.Contains(s, "◀═") && strings.Index(s, "◀═") < 30 {
			t.Errorf("a step arrow points back across the page: %q", s)
		}
	}
	all := ansi.Strip(strings.Join(after, "\n"))
	if !strings.Contains(all, "asks · 6m: Keep the amber accent") || !strings.Contains(all, "#390 review") {
		t.Errorf("an arrow is gone after the swap:\n%s", all)
	}
}

func TestTeamPickedBoxIsMarked(t *testing.T) {
	team := pipeline.BuildTeam(teamBusyFacts(teamNow))
	v := TeamView{Team: team, Now: teamNow, Status: teamStatus(teamNow), Picked: "k-auditor", Selected: "k-tester"}
	for _, size := range [][2]int{{180, 48}, {80, 30}} {
		s := ansi.Strip(strings.Join(RenderTeam(v, size[0], size[1]), "\n"))
		if !strings.Contains(s, TeamPickedMark) || strings.Count(s, TeamPickedMark) != 1 {
			t.Errorf("%dx%d: the picked box is not marked once:\n%s", size[0], size[1], s)
		}
	}
}

func TestTeamTargetBoxIsMarkedWhileCarrying(t *testing.T) {
	team := pipeline.BuildTeam(teamBusyFacts(teamNow))
	v := TeamView{Team: team, Now: teamNow, Status: teamStatus(teamNow), Picked: "k-auditor", Selected: "k-tester"}
	for _, size := range [][2]int{{180, 48}, {80, 30}} {
		s := ansi.Strip(strings.Join(RenderTeam(v, size[0], size[1]), "\n"))
		if strings.Count(s, TeamTargetMark) != 1 {
			t.Errorf("%dx%d: the box to swap with is not marked once:\n%s", size[0], size[1], s)
		}
	}
	v.Picked = ""
	if s := ansi.Strip(strings.Join(RenderTeam(v, 180, 48), "\n")); strings.Contains(s, TeamTargetMark) {
		t.Errorf("a target is marked with nothing picked up:\n%s", s)
	}
}
