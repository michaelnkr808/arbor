package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func TestPipelineDrawingBetweenTheLeaveAndTheKeyActsOnNobody(t *testing.T) {
	for _, key := range []string{"w", "r", "enter", "D"} {
		sc := diaScene(t, "pipeline")
		m := sc.m
		pipeSelect(t, m, "#7")
		m.View()
		m.pipe.box, m.pipe.boxName = "claude:gone", "ghost"
		m.View()
		m.View()
		if m.pipe.box != "claude:gone" {
			t.Fatalf("drawing the page moved the selection to %q", m.pipe.box)
		}
		tmux := len(sc.tmuxCalls(t))
		m.notice = ""
		cmd := pressCmd(m, key)
		if cmd != nil || m.tv.StopPending() || m.agents.ReplyOpen() || m.listQuestionOpen() || len(sc.tmuxCalls(t)) != tmux {
			t.Errorf("%s after the agent left acted on an agent: notice %q", key, m.notice)
		}
		if !strings.Contains(m.notice, "ghost is not on the diagram any more: pick an agent with j, k or Tab") || m.one.overlay != ovPipeline {
			t.Errorf("%s after the agent left: notice %q, overlay %q", key, m.notice, m.one.overlay.name())
		}
		if _, n, ok := m.pipelineSelectedNode(); !ok || n.Name != "first" {
			t.Errorf("after the notice the highlight is on %q", n.Name)
		}
		if aim, ok := m.pipelineAim(); ok {
			t.Errorf("after the notice the keys go to %q", aim.name)
		}
	}
}

func TestPipelineLeadThatIsNotRunningKeepsItsBoxAndSpecialists(t *testing.T) {
	sc := diaScene(t, "pipeline")
	m := sc.m
	in := m.agents.Inner()
	p := in.Projects[sc.a.ID]
	p.Lead = "absent-lead"
	p.Specialists = []string{"needy", "sleepy"}
	in.Projects[sc.a.ID] = p
	m.pipe.project = sc.a.ID
	m.View()
	team, _, _, _ := m.pipelineTeam()
	lead, ok := team.Lead()
	if !ok || lead.Name != "absent-lead" || lead.Running || lead.Tone != pipeline.ToneOff {
		t.Fatalf("the lead that is not running: %+v (%v)", lead, ok)
	}
	found := map[string]bool{}
	for _, n := range team.Nodes {
		if n.Kind == pipeline.NodeSpecialist {
			found[n.Name] = true
		}
	}
	if !found["needy"] || !found["sleepy"] {
		t.Errorf("specialists on the diagram: %v", found)
	}
	s := oneScreenText(m)
	if !strings.Contains(s, "absent-l") || !strings.Contains(s, "sleepy") {
		t.Errorf("the page does not draw the lead and its specialists:\n%s", s)
	}
	flowTeamBox(t, m, "absent-lead")
	tmux := len(sc.tmuxCalls(t))
	if cmd := pressCmd(m, "r"); cmd != nil || len(sc.tmuxCalls(t)) != tmux || !strings.Contains(m.notice, "absent-lead is not running") {
		t.Errorf("r on a lead that is not running: notice %q", m.notice)
	}
}

func TestPipelineWorkersQuestionLightsTheWorkerNotItsLead(t *testing.T) {
	sc := oneSceneKeys(t, 120, 34)
	m := sc.m
	lead := m.agents.Inner().Crews["ag000001"]
	lead.Workers = append([]crew.Worker(nil), lead.Workers...)
	lead.Workers[1].Report = crew.Report{Status: crew.ReportBlocked, Question: "which port should it use?", ID: "r-port", At: m.oneNow().Add(-time.Minute)}
	m.agents.Inner().Crews["ag000001"] = lead
	feed(m, command(m, "pipeline"))
	m.View()
	team, _, _, _ := m.pipelineTeam()
	var worker, owner pipeline.TeamNode
	for _, n := range team.Nodes {
		if n.Name == "second" {
			worker = n
		}
	}
	owner, _ = team.Node(worker.Owner)
	if worker.Tone != pipeline.ToneNeeds {
		t.Fatalf("the blocked worker is not orange: %+v", worker)
	}
	if owner.Tone == pipeline.ToneNeeds {
		t.Errorf("its lead %s turned orange for the worker's question", owner.Name)
	}
	you, _ := team.Node(pipeline.YouID)
	named := false
	for _, nd := range you.Needs {
		if nd.AgentKey == owner.Key {
			t.Errorf("you list the lead for its worker's question: %+v", nd)
		}
		if nd.AgentKey == worker.Key && strings.Contains(nd.Line, "which port") {
			named = true
		}
	}
	if !named {
		t.Errorf("you do not list the worker's question: %+v", you.Needs)
	}
	for _, e := range team.Edges {
		if e.Kind == pipeline.EdgeAsk && e.From == owner.ID {
			t.Errorf("an ask arrow from the lead: %+v", e)
		}
	}
}

func TestPipelineListCursorFollowsTheSelectionAlongArrows(t *testing.T) {
	m := flowTeamScene(t).m
	lead := flowTeamBox(t, m, "bg-one")
	team, _, _, _ := m.pipelineTeam()
	checked := 0
	for range team.Arrows(lead.ID) {
		press(m, "tab")
		_, n, _ := m.pipelineSelectedNode()
		if n.Name != "needy" && n.Name != "arbor-live-one" {
			continue
		}
		checked++
		if row, _ := m.agents.CursorRow(); row.Key != n.Key {
			t.Errorf("Tab to %s left the list's cursor on %q", n.Name, row.Key)
		}
	}
	if checked == 0 {
		t.Fatal("Tab never reached a listed specialist")
	}
}

func TestPipelineYouBoxSaysWhatEnterOpens(t *testing.T) {
	m := flowTeamScene(t).m
	flowTeamBox(t, m, "you")
	team, _, _, _ := m.pipelineTeam()
	if got := m.pipelineDetailKeys(team); !strings.Contains(got, "↵ open needy") || !strings.Contains(got, "r reply") {
		t.Errorf("the you box's keys: %q", got)
	}
	sc := requestScene(t)
	m = sc.m
	askFor(t, sc, "lit", m.oneNow())
	refreshRequests(m)
	feed(m, command(m, "pipeline"))
	refreshRequests(m)
	boards, _ := m.pipelineBoards()
	for _, b := range boards {
		m.pipe.project, m.pipe.box = b.Project.ID, pipeline.YouID
		team, _, _, _ = m.pipelineTeam()
		you, _ := team.Node(pipeline.YouID)
		for _, nd := range you.Needs {
			if nd.RequestID != "" {
				if got := m.pipelineDetailKeys(team); !strings.Contains(got, "↵ open the lead's request first") || strings.Contains(got, "r reply") {
					t.Errorf("the you box with a request: %q", got)
				}
				return
			}
		}
	}
	t.Fatal("no project shows the request")
}
