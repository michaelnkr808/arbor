package app

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func flowTeamScene(t *testing.T) *keyScene {
	t.Helper()
	sc := diaScene(t, "pipeline")
	in := sc.m.agents.Inner()
	p := in.Projects[sc.a.ID]
	p.Lead = "bg-one"
	p.Specialists = []string{"needy", "arbor-live-one", "sleepy"}
	in.Projects[sc.a.ID] = p
	sc.m.pipe.project = sc.a.ID
	sc.m.View()
	return sc
}

func flowTeamBox(t *testing.T, m *Model, name string) pipeline.TeamNode {
	t.Helper()
	team, _, _, _ := m.pipelineTeam()
	for _, n := range team.Nodes {
		if n.Name == name {
			m.pipe.box, m.pipe.boxName, m.pipe.boxAt = n.ID, n.Name, team.Index(n.ID)
			m.View()
			return n
		}
	}
	t.Fatalf("no box named %q: %+v", name, team.Nodes)
	return pipeline.TeamNode{}
}

func TestPipelineDrawsTheLeadAndEverySpecialistFromTheProject(t *testing.T) {
	m := flowTeamScene(t).m
	team, _, _, _ := m.pipelineTeam()
	kinds := map[string]pipeline.NodeKind{}
	for _, n := range team.Nodes {
		kinds[n.Name] = n.Kind
	}
	want := map[string]pipeline.NodeKind{"bg-one": pipeline.NodeLead, "needy": pipeline.NodeSpecialist, "arbor-live-one": pipeline.NodeSpecialist,
		"sleepy": pipeline.NodeSpecialist, "first": pipeline.NodeWorker, "second": pipeline.NodeWorker, "review": pipeline.NodeStep}
	for name, k := range want {
		if got, ok := kinds[name]; !ok || got != k {
			t.Errorf("%s: kind %v (on the diagram %v), want %v", name, got, ok, k)
		}
	}
	if n := flowTeamBox(t, m, "sleepy"); n.Tone != pipeline.ToneOff || n.Words != "not running" {
		t.Errorf("a specialist that is not running: %+v", n)
	}
	s := oneScreenText(m)
	for _, w := range []string{"sleepy", "not running", "arbor-live-", "bg…", "◆ you"} {
		if !strings.Contains(s, w) {
			t.Errorf("no %q on the page:\n%s", w, s)
		}
	}
}

func TestPipelineKeysGoToTheSelectedSpecialist(t *testing.T) {
	for _, name := range []string{"needy", "arbor-live-one"} {
		for _, key := range diaHandedKeys {
			k := key
			list := diaOnTheList(t, name, func(m *Model) { press(m, k) })
			sc := flowTeamScene(t)
			m := sc.m
			if n := flowTeamBox(t, m, name); n.Kind != pipeline.NodeSpecialist {
				t.Fatalf("%s is drawn as %v", name, n.Kind)
			}
			before := len(sc.tmuxCalls(t))
			press(m, k)
			m.View()
			if got := diaOutcomeOf(t, sc, before); got != list {
				t.Errorf("%s on the specialist %s:\n pipeline %+v\n list     %+v", k, name, got, list)
			}
			if m.one.overlay != ovPipeline {
				t.Errorf("%s on %s closed the page", k, name)
			}
		}
	}
}

func TestPipelineKeysOnASpecialistThatIsNotRunningOnlySaySo(t *testing.T) {
	sc := flowTeamScene(t)
	m := sc.m
	flowTeamBox(t, m, "sleepy")
	tmux := len(sc.tmuxCalls(t))
	for _, k := range diaHandedKeys {
		m.notice = ""
		if cmd := pressCmd(m, k); cmd != nil || len(sc.tmuxCalls(t)) != tmux {
			t.Errorf("%s on a specialist that is not running did something", k)
		}
		if !strings.Contains(m.notice, "sleepy is not running") || m.one.overlay != ovPipeline {
			t.Errorf("%s on a specialist that is not running: notice %q", k, m.notice)
		}
	}
}

func TestPipelineJKVisitEveryBoxAndTabFollowsTheArrows(t *testing.T) {
	m := flowTeamScene(t).m
	team, _, _, _ := m.pipelineTeam()
	press(m, "g")
	seen := map[string]bool{m.pipe.box: true}
	for range team.Nodes {
		press(m, "j")
		seen[m.pipe.box] = true
	}
	for _, n := range team.Nodes {
		if !seen[n.ID] {
			t.Errorf("j never reached %s", n.Name)
		}
	}
	if m.pipe.box != team.Nodes[len(team.Nodes)-1].ID {
		t.Errorf("j past the last box went to %q", m.pipe.box)
	}
	lead := flowTeamBox(t, m, "bg-one")
	ends := team.Arrows(lead.ID)
	if len(ends) < 3 {
		t.Fatalf("the lead has %d arrows", len(ends))
	}
	for i := range ends {
		press(m, "tab")
		if m.pipe.box != ends[i] {
			t.Errorf("tab %d went to %q, want %q", i+1, m.pipe.box, ends[i])
		}
		if !strings.Contains(m.notice, "bg-one ── ") {
			t.Errorf("tab %d: notice %q", i+1, m.notice)
		}
	}
	press(m, "tab")
	if m.pipe.box != ends[0] || !strings.Contains(m.notice, "(1 of ") {
		t.Errorf("tab after the last arrow went to %q (%q)", m.pipe.box, m.notice)
	}
	press(m, "shift+tab")
	if m.pipe.box != ends[len(ends)-1] {
		t.Errorf("shift+tab went to %q, want %q", m.pipe.box, ends[len(ends)-1])
	}
	press(m, "j")
	if m.pipe.anchor != "" {
		t.Errorf("j kept the arrows of %q", m.pipe.anchor)
	}
	from := m.pipe.box
	press(m, "tab")
	if m.pipe.anchor != from {
		t.Errorf("tab after j follows the arrows of %q, want %q", m.pipe.anchor, from)
	}
}

func TestPipelineHMovesToTheOwnerAndLToTheNextStep(t *testing.T) {
	m := flowTeamScene(t).m
	flowTeamBox(t, m, "first")
	press(m, "h")
	if _, n, _ := m.pipelineSelectedNode(); n.Name != "bg-one" {
		t.Errorf("h from a worker went to %q", n.Name)
	}
	flowTeamBox(t, m, "review")
	press(m, "l")
	if _, n, _ := m.pipelineSelectedNode(); n.Name != "check" {
		t.Errorf("l from review went to %q", n.Name)
	}
}

func TestPipelineOOpensTheSelectedBoxsPullRequest(t *testing.T) {
	m := flowTeamScene(t).m
	var opened []string
	m.inboxOpener = func(_ context.Context, url string) error {
		opened = append(opened, url)
		return nil
	}
	flowTeamBox(t, m, "first")
	feed(m, pressCmd(m, "o"))
	flowTeamBox(t, m, "review")
	feed(m, pressCmd(m, "o"))
	flowTeamBox(t, m, "second")
	feed(m, pressCmd(m, "o"))
	if len(opened) != 2 || !strings.HasSuffix(opened[0], "/pull/7") || !strings.HasSuffix(opened[1], "/pull/9") {
		t.Errorf("opened %q", opened)
	}
	if !strings.Contains(m.notice, "second has none on the diagram") {
		t.Errorf("o on a box with no pull request: %q", m.notice)
	}
}

func TestPipelineSelectionStaysOnTheAgentAcrossAReadAndFallsToTheNearestBox(t *testing.T) {
	m := flowTeamScene(t).m
	flowTeamBox(t, m, "second")
	m.pipe.reading = false
	feed(m, m.pipelineRead())
	if _, n, _ := m.pipelineSelectedNode(); n.Name != "second" {
		t.Errorf("a read moved the selection to %q", n.Name)
	}
	at := m.pipe.boxAt
	m.pipe.box, m.pipe.boxName = "claude:gone", "ghost"
	m.pipe.reading = false
	feed(m, m.pipelineRead())
	team, _, _, _ := m.pipelineTeam()
	if want := team.Nodes[min(at, len(team.Nodes)-1)].ID; m.pipe.box != want {
		t.Errorf("after the agent left, the selection is %q, want the box at its place %q", m.pipe.box, want)
	}
}

func TestPipelineDonePanelSitsUnderTheDiagramAndDListsAll(t *testing.T) {
	m := flowTeamScene(t).m
	s := oneScreenText(m)
	if !strings.Contains(s, "d lists all") || !pageDiagram.MatchString(s) {
		t.Fatalf("no done panel under the diagram:\n%s", s)
	}
	press(m, "d")
	if !m.pipe.doneOpen || pageDiagram.MatchString(oneScreenText(m)) {
		t.Errorf("d did not list everything done")
	}
	press(m, "d")
	if m.pipe.doneOpen || m.one.overlay != ovPipeline {
		t.Errorf("d again did not go back to the diagram")
	}
}

func TestPipelineFixLoopNobodyIsOnSitsInReviewWithoutCommentText(t *testing.T) {
	sc := oneSceneKeys(t, 120, 34)
	m := sc.m
	var calls []string
	var mu sync.Mutex
	m.inboxPoller = flowPoller(&calls, &mu)
	feed(m, command(m, "pipeline"))
	team, _, _, _ := m.pipelineTeam()
	review, ok := team.Node(pipeline.StepID(pipeline.InReview))
	found := false
	for _, it := range review.Items {
		if it.PR != nil && it.PR.Number == 12 && it.Block == pipeline.InFix {
			found = true
		}
	}
	if !ok || !found {
		t.Fatalf("#12, back from review with findings, is not in the review step: %+v", review.Items)
	}
	s := oneScreenText(m)
	if !strings.Contains(s, "✗ #12") {
		t.Errorf("no ✗ #12 on the page:\n%s", s)
	}
	if strings.Contains(s, "Looked again") {
		t.Errorf("a comment's text reached the page:\n%s", s)
	}
	press(m, "esc")
	if strings.Contains(oneScreenText(m), "✗ #12") {
		t.Error("Esc did not leave the page")
	}
}
