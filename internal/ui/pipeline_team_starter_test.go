package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func starterFacts(started, subagents int) pipeline.TeamFacts {
	kinds := programs.All()
	lead := teamAgent("k-lead", "head", "lead", pipeline.StateWorking)
	spec := teamAgent("k-spec", "tester", "agent", pipeline.StateWorking)
	f := pipeline.TeamFacts{Board: pipeline.Board{Project: pipeline.Project{ID: "p1", Name: "demo", Lead: "head"}, Flow: &pipeline.FlowInfo{}},
		Specialists: []string{"tester", "auditor"}, Looked: teamNow, Now: teamNow}
	f.Members = []pipeline.TeamMember{{Agent: lead, Since: teamNow},
		{Agent: spec, Specialist: true, Since: teamNow},
		{Agent: teamAgent("k-aud", "auditor", "agent", pipeline.StateIdle), Specialist: true, Since: teamNow}}
	for i := 0; i < started; i++ {
		a := teamAgent(fmt.Sprintf("k-a%d", i), fmt.Sprintf("arb-%d", i), "agent", pipeline.StateWorking)
		a.Program = kinds[i%len(kinds)].ID
		f.Members = append(f.Members, pipeline.TeamMember{Agent: a, StartedBy: "k-spec", Since: teamNow})
	}
	for i := 0; i < subagents; i++ {
		a := teamAgent(fmt.Sprintf("k-s%d", i), fmt.Sprintf("sub-%d", i), "worker", pipeline.StateWorking)
		a.LeadKey = "k-spec"
		f.Members = append(f.Members, pipeline.TeamMember{Agent: a, Since: teamNow})
	}
	return f
}

func starterBoxesWhole(t *testing.T, what string, lines []string) {
	t.Helper()
	var grid [][]rune
	for _, l := range lines {
		grid = append(grid, []rune(l))
	}
	at := func(y, x int) rune {
		if y < len(grid) && x < len(grid[y]) {
			return grid[y][x]
		}
		return 0
	}
	for y, row := range grid {
		for x, r := range row {
			if r != '╭' || at(y, x+2) != ' ' {
				continue
			}
			right := x + 1
			for right < len(row) && row[right] != '╮' && row[right] != '╭' {
				right++
			}
			bottom := y + 1
			for bottom < len(grid) && strings.ContainsRune("│├┤┼║╟╢┆┊┃╎▶◀", at(bottom, x)) && at(bottom, x) != 0 {
				bottom++
			}
			if at(y, right) != '╮' || at(bottom, x) != '╰' || at(bottom, right) != '╯' {
				t.Errorf("%s: the box at line %d column %d is broken:\n%s", what, y, x, strings.Join(lines, "\n"))
				return
			}
		}
	}
}

func TestWorkersStartedUnderASpecialistNeverOverlapOrRunOff(t *testing.T) {
	for _, started := range []int{0, 1, 3} {
		for _, subagents := range []int{0, 2} {
			f := starterFacts(started, subagents)
			team := pipeline.BuildTeam(f)
			if got := len(team.Children("k-spec")); got != started+subagents {
				t.Fatalf("%d started and %d subagents: %d beside the specialist", started, subagents, got)
			}
			for _, width := range []int{80, 120, 200} {
				what := fmt.Sprintf("%d started, %d subagents, %d wide", started, subagents, width)
				screen := stripAll(teamRender(t, f, "", width, 60))
				picture := TeamPicture(TeamView{Team: team, Now: teamNow, Status: pipeline.Status{Now: teamNow}}, width)
				for kind, lines := range map[string][]string{"screen": screen, "picture": picture} {
					starterBoxesWhole(t, what+" "+kind, lines)
					s := strings.Join(lines, "\n")
					for _, n := range team.Children("k-spec") {
						if !strings.Contains(s, n.Name) {
							t.Errorf("%s %s: no %s in\n%s", what, kind, n.Name, s)
						}
					}
					for _, l := range lines {
						if wide := len([]rune(l)); wide > width {
							t.Errorf("%s %s: a line is %d wide: %q", what, kind, wide, l)
						}
					}
				}
			}
		}
	}
}

func TestTwoStartedWorkersAreDrawnBesideTheirSpecialist(t *testing.T) {
	lines := stripAll(teamRender(t, starterFacts(2, 0), "", 120, 40))
	column := func(word string) int {
		for _, l := range lines {
			if i := strings.Index(l, word); i >= 0 {
				return len([]rune(l[:i]))
			}
		}
		t.Fatalf("no %q in\n%s", word, strings.Join(lines, "\n"))
		return 0
	}
	if column("arb-0") <= column("tester") || column("arb-1") <= column("tester") {
		t.Errorf("the workers are not to the right of their specialist:\n%s", strings.Join(lines, "\n"))
	}
	t.Log("\n" + strings.Join(lines, "\n"))
}
