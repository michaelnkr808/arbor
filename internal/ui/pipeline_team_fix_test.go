package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func TestTeamChipKeepsItsNumberAtEveryWideWidth(t *testing.T) {
	wide := 0
	for w := 96; w <= 170; w++ {
		lines := stripAll(teamRender(t, teamBusyFacts(teamNow), "", w, 50))
		s := strings.Join(lines, "\n")
		if !strings.Contains(s, "─ ◆ you") {
			continue
		}
		wide++
		numbered := false
		for _, l := range lines {
			if strings.Contains(l, "══ #390") || strings.Contains(l, "◀═ #390") || strings.Contains(l, "═ #390") {
				numbered = true
			}
			if strings.Contains(l, "═ +") {
				t.Errorf("%d columns: a chip folded into a count: %q", w, l)
			}
		}
		if !numbered {
			t.Errorf("%d columns: no chip carries #390:\n%s", w, s)
		}
	}
	if wide < 20 {
		t.Errorf("only %d widths drew the diagram", wide)
	}
}

func TestTeamStepBoxLeavesOutWorkThatRidesAnArrow(t *testing.T) {
	lines := teamRender(t, teamBusyFacts(teamNow), "", 170, 50)
	s := strings.Join(stripAll(lines), "\n")
	if strings.Contains(s, "┆ #390") {
		t.Errorf("#390 rides the arrow and is listed in the review box too:\n%s", s)
	}
	if !strings.Contains(s, "1 on its arrow") || !strings.Contains(s, "#390 review") {
		t.Errorf("the review box does not say its work is on the arrow:\n%s", s)
	}
	team := pipeline.BuildTeam(teamBusyFacts(teamNow))
	if !team.Riding("i-390") || team.Riding("i-389") {
		t.Errorf("riding: #390 %v, #389 %v", team.Riding("i-390"), team.Riding("i-389"))
	}
}

func teamNoLeadFacts() pipeline.TeamFacts {
	tester := teamAgent("k-tester", "tester", "agent", pipeline.StateIdle)
	return pipeline.TeamFacts{
		Board:       pipeline.Board{Project: pipeline.Project{ID: "p1", Name: "api", Lead: "api-lead"}},
		Members:     []pipeline.TeamMember{{Agent: tester, Specialist: true, Since: teamNow.Add(-time.Hour)}},
		Specialists: []string{"tester", "api-tester"},
		Now:         teamNow,
	}
}

func TestTeamLeadThatIsNotRunningStillHasItsBoxAndSpecialists(t *testing.T) {
	team := pipeline.BuildTeam(teamNoLeadFacts())
	lead, ok := team.Lead()
	if !ok || lead.Name != "api-lead" || lead.Tone != pipeline.ToneOff || lead.Running || lead.Key != "" {
		t.Fatalf("the lead that is not running: %+v (%v)", lead, ok)
	}
	var names []string
	for _, n := range team.Nodes {
		if n.Kind == pipeline.NodeSpecialist {
			names = append(names, n.Name)
			if n.Owner != lead.ID {
				t.Errorf("%s hangs under %q, not the lead", n.Name, n.Owner)
			}
		}
	}
	if strings.Join(names, " ") != "tester api-tester" {
		t.Errorf("specialists %q", names)
	}
	for _, sz := range [][2]int{{170, 50}, {80, 24}} {
		lines := RenderTeam(TeamView{Team: team, Now: teamNow, Status: pipeline.Status{Now: teamNow}}, sz[0], sz[1])
		teamHas(t, "no lead running", lines, "api-lead", "api-tester", "not running", "tester")
	}
}

func TestTeamOneLaneBesideTheLeadHasNoStrayCrossing(t *testing.T) {
	f := pipeline.TeamFacts{
		Board:       pipeline.Board{Project: pipeline.Project{ID: "p1", Name: "api", Lead: "api-lead"}},
		Specialists: []string{"api-tester"},
		Now:         teamNow,
	}
	for _, w := range []int{170, 140, 120} {
		lines := stripAll(RenderTeam(TeamView{Team: pipeline.BuildTeam(f), Now: teamNow, Status: pipeline.Status{Now: teamNow}}, w, 50))
		s := strings.Join(lines, "\n")
		if !strings.Contains(s, "◌ api-lead") {
			t.Fatalf("%d columns: no dashed lead box:\n%s", w, s)
		}
		for _, bad := range []string{"┼", "┤", "├", "┬", "┴"} {
			if strings.Contains(s, bad) {
				t.Errorf("%d columns: a stray %q in a quiet project:\n%s", w, bad, s)
			}
		}
	}
}

func TestTeamWorkersQuestionLightsOnlyTheWorker(t *testing.T) {
	lead := teamAgent("k-lead", "lead-a", "lead", pipeline.StateWorking)
	w := teamAgent("k-w", "port-worker", "worker", pipeline.StateNeedsYou)
	w.LeadKey = "k-lead"
	f := pipeline.TeamFacts{
		Board: pipeline.Board{Project: pipeline.Project{ID: "p1", Name: "webapp", Lead: "lead-a"}},
		Members: []pipeline.TeamMember{{Agent: lead, Since: teamNow.Add(-time.Minute)},
			{Agent: w, Since: teamNow.Add(-2 * time.Minute), Asks: "which port?", AsksAt: teamNow.Add(-2 * time.Minute)}},
		Needs: []pipeline.Need{{Key: "agent:k-w", ProjectID: "p1", Name: "port-worker", Line: "which port?", When: teamNow.Add(-2 * time.Minute), AgentKey: "k-w"}},
		Now:   teamNow,
	}
	team := pipeline.BuildTeam(f)
	if l, _ := team.Lead(); l.Tone == pipeline.ToneNeeds {
		t.Errorf("the lead turned orange for its worker's question")
	}
	var askers []string
	for _, e := range team.Edges {
		if e.Kind == pipeline.EdgeAsk {
			askers = append(askers, e.From)
		}
	}
	if strings.Join(askers, " ") != "k-w" {
		t.Errorf("asks come from %q, want the worker only", askers)
	}
	lines := RenderTeam(TeamView{Team: team, Now: teamNow, Status: pipeline.Status{Now: teamNow}}, 80, 24)
	if n := strings.Count(strings.Join(stripAll(lines), "\n"), "◀── asks"); n != 1 {
		t.Errorf("the outline shows %d asks lines for one question:\n%s", n, strings.Join(stripAll(lines), "\n"))
	}
}

func TestTeamSpecialistsPullRequestIsAGuess(t *testing.T) {
	team := pipeline.BuildTeam(teamBusyFacts(teamNow))
	if !team.PRGuessed("k-tester") {
		t.Error("the tester's pull request is not marked as a guess")
	}
	if team.PRGuessed("k-picker") {
		t.Error("the picker's own pull request is marked as a guess")
	}
}
