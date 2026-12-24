package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func TestTheOutlineSaysLiveOnTheLeadASpecialistAndAWorker(t *testing.T) {
	live := func(key, name, role string) pipeline.Agent {
		a := teamAgent(key, name, role, pipeline.StateIdle)
		a.Words = "live"
		return a
	}
	w := live("k-w", "port-worker", "worker")
	w.LeadKey = "k-s"
	f := pipeline.TeamFacts{
		Board:       pipeline.Board{Project: pipeline.Project{ID: "p1", Name: "webapp", Lead: "boss"}},
		Members:     []pipeline.TeamMember{{Agent: live("k-l", "boss", "lead")}, {Agent: live("k-s", "tester", "agent"), Specialist: true}, {Agent: w}},
		Specialists: []string{"tester"},
		Now:         teamNow,
	}
	team := pipeline.BuildTeam(f)
	if team.Live != 3 || team.Idle != 0 || team.Working != 0 {
		t.Errorf("%d live, %d idle, %d working; want 3, 0, 0", team.Live, team.Idle, team.Working)
	}
	lines := stripAll(RenderTeam(TeamView{Team: team, Now: teamNow, Status: pipeline.Status{Now: teamNow}}, 80, 24))
	for _, name := range []string{"boss", "tester", "port-worker"} {
		row := teamLineWith(lines, "○ "+name)
		if !strings.Contains(row, "  live") {
			t.Errorf("%s: the outline's row is %q, without live", name, row)
		}
	}
	dot, colour := dotFor(OneIdle, "live")
	for _, n := range team.Nodes {
		if !n.Agent() {
			continue
		}
		if toneMark(n.Tone) != dot || fcStyle(toneCls(n.Tone)).GetForeground() != lipgloss.TerminalColor(colour) {
			t.Errorf("%s: mark %q in %v, the list draws %q in %v", n.Name, toneMark(n.Tone), fcStyle(toneCls(n.Tone)).GetForeground(), dot, colour)
		}
	}
}
