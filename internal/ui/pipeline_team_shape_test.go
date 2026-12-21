package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func teamManyFacts(n int) pipeline.TeamFacts {
	lead := teamAgent("k-lead", "arbor-head-2", "lead", pipeline.StateWorking)
	b := pipeline.Board{Project: pipeline.Project{ID: "p1", Name: "demo", Lead: "arbor-head-2"}}
	members := []pipeline.TeamMember{{Agent: lead, Since: teamNow, Line: "planning"}}
	for i := 0; i < n; i++ {
		st := pipeline.StateIdle
		if i%3 == 0 {
			st = pipeline.StateWorking
		}
		w := teamAgent(fmt.Sprintf("k-w%d", i), fmt.Sprintf("worker-%d", i), "worker", st)
		w.LeadKey = "k-lead"
		members = append(members, pipeline.TeamMember{Agent: w, Since: teamNow, Task: "a task"})
	}
	return pipeline.TeamFacts{Board: b, Members: members, Looked: teamNow, Now: teamNow}
}

func TestTeamLayoutDoesNotDependOnAgentCount(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {220, 60}} {
		for _, n := range []int{0, 2, 9, 30} {
			lines := stripAll(teamRender(t, teamManyFacts(n), "", size[0], size[1]))
			s := strings.Join(lines, "\n")
			if !strings.Contains(s, "╭") {
				t.Errorf("%dx%d with %d agents is not drawn as boxes:\n%s", size[0], size[1], n, s)
			}
			head := lines[0]
			for _, w := range []string{"demo", "◇ nothing waits on you", "working", "idle", "done"} {
				if !strings.Contains(head, w) {
					t.Errorf("%dx%d with %d agents: header has no %q: %q", size[0], size[1], n, w, head)
				}
			}
			if strings.Contains(head, " work ") {
				t.Errorf("header says work: %q", head)
			}
		}
	}
}

func TestTeamHeaderIsTheSameInBoxesAndOutline(t *testing.T) {
	f := teamManyFacts(4)
	wide := stripAll(teamRender(t, f, "", 130, 40))[0]
	short := stripAll(teamRender(t, f, "", 130, 12))[0]
	if strings.Join(strings.Fields(wide), " ") != strings.Join(strings.Fields(short), " ") {
		t.Errorf("header differs:\n%q\n%q", wide, short)
	}
	narrow := stripAll(teamRender(t, f, "", 80, 24))[0]
	for _, w := range []string{"working", "idle", "done"} {
		if !strings.Contains(narrow, w) {
			t.Errorf("80x24 header has no %q: %q", w, narrow)
		}
	}
}

func TestTeamYouBoxIsNeverCutFrom120(t *testing.T) {
	for _, w := range []int{120, 140, 220} {
		s := strings.Join(stripAll(teamRender(t, teamManyFacts(2), "", w, 40)), "\n")
		if !strings.Contains(s, "nothing waits") || !strings.Contains(s, "on you") || strings.Contains(s, "nothing waits on…") {
			t.Errorf("%d wide: you box is cut:\n%s", w, s)
		}
	}
}

func TestTeamBoxesSayHowManyAgentsAreHidden(t *testing.T) {
	s := strings.Join(stripAll(teamRender(t, teamManyFacts(30), "", 120, 40)), "\n")
	if !strings.Contains(s, " more agents, a taller window shows them") || !strings.Contains(s, "+") {
		t.Errorf("no hidden-agents line in the boxes view:\n%s", s)
	}
	if strings.Contains(strings.Join(stripAll(teamRender(t, teamManyFacts(3), "", 120, 40)), "\n"), "more agents") {
		t.Error("the hidden-agents line shows when every agent is drawn")
	}
}

func TestTeamOutlineSaysHowManyAgentsAreHidden(t *testing.T) {
	lines := stripAll(teamRender(t, teamManyFacts(30), "", 80, 24))
	s := strings.Join(lines, "\n")
	if !strings.Contains(s, "more agents, j k scroll through them") {
		t.Errorf("no hidden-agents line at 80x24:\n%s", s)
	}
	if strings.Contains(strings.Join(stripAll(teamRender(t, teamManyFacts(3), "", 80, 24)), "\n"), "more agents") {
		t.Error("the hidden-agents line shows when every agent is drawn")
	}
}

func TestTeamBoxKeepsTheProgramMarkWhenItCutsTheName(t *testing.T) {
	n := pipeline.TeamNode{Kind: pipeline.NodeWorker, Name: "a-very-long-worker-name", Program: programs.IDClaudeCode, Running: true, Tone: pipeline.ToneWorking}
	full := nodeTitle(n)
	cut := nodeTitleFit(n, 16)
	if ansi.StringWidth(cut) > 16 || !strings.Contains(cut, "…") {
		t.Fatalf("title not cut to the room: %q", cut)
	}
	mark := strings.TrimPrefix(full, "● a-very-long-worker-name")
	if mark == "" || !strings.HasSuffix(cut, mark) {
		t.Errorf("the program mark is lost: full %q cut %q", full, cut)
	}
}
