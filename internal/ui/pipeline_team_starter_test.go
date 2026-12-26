package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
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

func shortFacts(started, subagents int, asking bool) pipeline.TeamFacts {
	f := pipeline.TeamFacts{Board: pipeline.Board{Project: pipeline.Project{ID: "p1", Name: "demo", Lead: "head"}, Flow: &pipeline.FlowInfo{}},
		Specialists: []string{"auditor", "critic", "tester"}, Looked: teamNow, Now: teamNow}
	f.Members = []pipeline.TeamMember{{Agent: teamAgent("k-lead", "head", "lead", pipeline.StateWorking), Since: teamNow}}
	for _, name := range f.Specialists {
		f.Members = append(f.Members, pipeline.TeamMember{Agent: teamAgent("k-"+name, name, "agent", pipeline.StateIdle), Specialist: true, Since: teamNow})
	}
	state := pipeline.StateWorking
	if asking {
		state = pipeline.StateNeedsYou
	}
	for i := 0; i < started; i++ {
		a := teamAgent(fmt.Sprintf("k-a%d", i), fmt.Sprintf("arb-%d", i), "agent", state)
		f.Members = append(f.Members, pipeline.TeamMember{Agent: a, StartedBy: "k-tester", Since: teamNow})
	}
	for i := 0; i < subagents; i++ {
		a := teamAgent(fmt.Sprintf("k-s%d", i), fmt.Sprintf("sub-%d", i), "worker", state)
		a.LeadKey = "k-tester"
		f.Members = append(f.Members, pipeline.TeamMember{Agent: a, Since: teamNow})
	}
	return f
}

var moreAgents = regexp.MustCompile(`\+(\d+) more agents`)

func drawnAndCounted(t *testing.T, f pipeline.TeamFacts, width, height int) (map[string]bool, int) {
	t.Helper()
	lines := stripAll(teamRender(t, f, "", width, height))
	drawn, counted := map[string]bool{}, 0
	for _, l := range lines {
		if m := moreAgents.FindStringSubmatch(l); m != nil {
			counted, _ = strconv.Atoi(m[1])
		}
		for _, n := range pipeline.BuildTeam(f).Nodes {
			if n.Agent() && n.Kind != pipeline.NodeLead && (strings.Contains(l, "● "+n.Name) || strings.Contains(l, "○ "+n.Name) || strings.Contains(l, "◆ "+n.Name) && !strings.Contains(l, "asks ·")) {
				drawn[n.Name] = true
			}
		}
	}
	return drawn, counted
}

func TestAShortPageDrawsOrCountsEveryAgentAndKeepsSpecialistsOverTheirWorkers(t *testing.T) {
	for _, c := range []struct{ started, subagents int }{{4, 0}, {0, 4}, {2, 2}, {3, 0}} {
		f := shortFacts(c.started, c.subagents, false)
		total := 3 + c.started + c.subagents
		for _, width := range []int{80, 100, 140, 200} {
			for height := 20; height <= 44; height++ {
				drawn, counted := drawnAndCounted(t, f, width, height)
				if width < teamWideLeast && height < 24 {
					continue
				}
				if len(drawn)+counted != total {
					t.Errorf("%d started, %d subagents, %dx%d: %d drawn %v and %d counted, %d agents", c.started, c.subagents, width, height, len(drawn), drawn, counted, total)
				}
				if width < teamWideLeast {
					continue
				}
				without, _ := drawnAndCounted(t, shortFacts(0, 0, false), width, height)
				for name := range without {
					if !drawn[name] {
						t.Errorf("%d started, %d subagents, %dx%d: the workers pushed %s off the page", c.started, c.subagents, width, height, name)
					}
				}
			}
		}
	}
}

func TestTheOutlineSaysWhichWorkerAsksYou(t *testing.T) {
	lines := stripAll(teamRender(t, shortFacts(1, 1, true), "", 80, 40))
	for _, name := range []string{"arb-0", "sub-0"} {
		found := false
		for _, l := range lines {
			found = found || strings.Contains(l, name) && strings.Contains(l, "asks you")
		}
		if !found {
			t.Errorf("%s does not say it asks you:\n%s", name, strings.Join(lines, "\n"))
		}
	}
}

func TestTheSelectedAgentIsAlwaysOnTheShortPage(t *testing.T) {
	for _, c := range []struct{ started, subagents int }{{4, 0}, {0, 4}, {2, 2}, {9, 3}} {
		f := shortFacts(c.started, c.subagents, false)
		team := pipeline.BuildTeam(f)
		total := 3 + c.started + c.subagents
		for _, sel := range team.Nodes {
			if !sel.Agent() {
				continue
			}
			for _, width := range []int{80, 100, 140, 200} {
				for height := 20; height <= 44; height++ {
					page := &LightPage{}
					lines := stripAll(RenderTeam(TeamView{Team: team, Selected: sel.ID, Now: f.Now, Status: teamStatus(f.Now), Page: page}, width, height))
					what := fmt.Sprintf("%d started, %d subagents, %s at %dx%d", c.started, c.subagents, sel.Name, width, height)
					if page.wide == nil {
						marked := false
						for _, l := range lines {
							marked = marked || strings.Contains(l, "▎") && strings.Contains(l, sel.Name)
						}
						if !marked {
							t.Errorf("%s: not marked in the outline:\n%s", what, strings.Join(lines, "\n"))
							return
						}
						continue
					}
					if _, ok := page.wide.boxes[sel.ID]; !ok {
						t.Errorf("%s: no box:\n%s", what, strings.Join(lines, "\n"))
						return
					}
					drawn, counted := 0, 0
					for _, n := range team.Nodes {
						if _, ok := page.wide.boxes[n.ID]; ok && n.Agent() && n.Kind != pipeline.NodeLead {
							drawn++
						}
					}
					for _, l := range lines {
						if m := moreAgents.FindStringSubmatch(l); m != nil {
							counted, _ = strconv.Atoi(m[1])
						}
					}
					if drawn+counted != total {
						t.Errorf("%s: %d boxes and %d counted, %d agents", what, drawn, counted, total)
						return
					}
				}
			}
		}
	}
}

func TestOneSpecialistWithManyWorkersIsListedWhole(t *testing.T) {
	for _, c := range []struct{ started, subagents int }{{12, 0}, {0, 12}} {
		f := shortFacts(c.started, c.subagents, false)
		f.Specialists = []string{"tester"}
		f.Members = slices.DeleteFunc(f.Members, func(m pipeline.TeamMember) bool {
			return m.Agent.Name == "auditor" || m.Agent.Name == "critic"
		})
		for _, width := range []int{80, 100, 140, 200} {
			lines := strings.Join(stripAll(teamRender(t, f, "", width, 44)), "\n")
			for _, n := range pipeline.BuildTeam(f).Children("k-tester") {
				if !strings.Contains(lines, n.Name) {
					t.Errorf("%d started, %d subagents, %d wide: no %s in\n%s", c.started, c.subagents, width, n.Name, lines)
					break
				}
			}
		}
	}
}
