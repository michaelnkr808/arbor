package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func pipeAgentInSecondProject(t *testing.T, sc *keyScene) {
	t.Helper()
	crews := sc.m.agents.Inner().Crews
	sc.listing(
		interactive("i0000001", "one", sc.a.Path, 500, "working", "busy"),
		working("ag000001", "bg-one", sc.a.Path),
		blocked("ag000002", "needy", sc.a.Path),
		interactive("i0000009", "far", "/nowhere", 850, "working", "busy"),
		interactive("i0000008", "term", sc.a.Path, 900, "working", "busy"),
		working("b0000001", "beta", sc.b.Path),
	)
	sc.poll(t)
	sc.m.agents.Inner().Crews = crews
	sc.m.View()
}

func pipeBoardIDs(m *Model) map[string]bool {
	boards, _ := m.pipelineBoards()
	got := map[string]bool{}
	for _, b := range boards {
		got[b.Project.ID] = true
	}
	return got
}

func TestPipelineSkipsAProjectWithNoAgentAndOnlyAMergedPR(t *testing.T) {
	sc := pipeScene(t)
	m := sc.m
	now := m.oneNow()
	m.inbox.PRs.Repos[sc.b.ID] = "o/parent"
	m.inbox.PRs.Flow = true
	m.inbox.PRs.Merged = []inboxview.MergedPR{{Repo: "o/parent", Number: 3, Title: "old", HeadRef: "old", ProjectID: sc.b.ID, MergedAt: now.Add(-time.Hour)}}
	got := pipeBoardIDs(m)
	if got[sc.b.ID] {
		t.Errorf("an agentless project with only a merged PR has a board")
	}
	if !got[sc.a.ID] {
		t.Errorf("the project with agents lost its board")
	}
	if _, _, count, ok := m.pipelineTeam(); !ok || count != 1 {
		t.Errorf("project count = %d (ok %v), want 1", count, ok)
	}
}

func TestPipelineKeepsAProjectWithNoAgentWhenAPRWaitsOnTheOwner(t *testing.T) {
	sc := pipeScene(t)
	m := sc.m
	now := m.oneNow()
	m.inbox.Requests = []inboxview.Item{{ProjectID: sc.b.ID, Project: sc.b.Name, Title: "a specialist", Line: "needs a word", When: now.Add(-time.Hour), RequestID: "req-1"}}
	if !pipeBoardIDs(m)[sc.b.ID] {
		t.Errorf("an agentless project with a PR waiting on the owner has no board")
	}
}

func TestPipelineSaysSoWhenNoProjectQualifies(t *testing.T) {
	e := newDeskEnv(t)
	e.listing()
	e.poll(t)
	m := e.m
	if got := m.pipelineText(120, 30); !strings.Contains(got, "No project has an agent") {
		t.Errorf("empty page says %q", got)
	}
}

func TestPipelineKeepsAProjectWithNoAgentForAPROnYourWord(t *testing.T) {
	sc := pipeScene(t)
	m := sc.m
	now := m.oneNow()
	var pull pipeline.GHPull
	head := strings.Repeat("a", 40)
	if err := json.Unmarshal([]byte(`{"number":21,"headRefOid":"`+head+`","commits":[{"oid":"`+head+`","committedDate":"2026-01-02T05:00:00Z"}],"reviews":[{"state":"APPROVED","authorAssociation":"OWNER","commit":{"oid":"`+head+`"},"submittedAt":"2026-01-02T06:00:00Z"}]}`), &pull); err != nil {
		t.Fatal(err)
	}
	m.pipe.git = nil
	m.inbox.PRs.Flow = true
	m.inbox.PRs.Repos[sc.b.ID] = "o/parent"
	m.inbox.PRs.PRs = append(m.inbox.PRs.PRs, inboxview.PR{Repo: "o/parent", Number: 21, Title: "ready", URL: "https://github.com/o/parent/pull/21", HeadRef: "ready-x", ProjectID: sc.b.ID, Updated: now.Add(-time.Hour), Pull: &pull})
	if !pipeBoardIDs(m)[sc.b.ID] {
		t.Errorf("an agentless project with a PR on your word has no board")
	}
}

func pipeAgentLeavesSecondProject(t *testing.T, sc *keyScene) {
	t.Helper()
	crews := sc.m.agents.Inner().Crews
	sc.listing(
		interactive("i0000001", "one", sc.a.Path, 500, "working", "busy"),
		working("ag000001", "bg-one", sc.a.Path),
		blocked("ag000002", "needy", sc.a.Path),
		interactive("i0000009", "far", "/nowhere", 850, "working", "busy"),
		interactive("i0000008", "term", sc.a.Path, 900, "working", "busy"),
	)
	sc.poll(t)
	sc.m.agents.Inner().Crews = crews
	sc.m.View()
}

func pipeOnSecondProject(t *testing.T) *keyScene {
	t.Helper()
	sc := pipeScene(t)
	pipeAgentInSecondProject(t, sc)
	press(sc.m, "]")
	sc.m.View()
	pipeWantShown(t, sc.m, sc.b.ID, 2)
	return sc
}

func pipeWantShown(t *testing.T, m *Model, id string, of int) {
	t.Helper()
	team, _, count, ok := m.pipelineTeam()
	if !ok || team.Project.ID != id || count != of {
		t.Fatalf("shown %s of %d, want %s of %d", team.Project.ID, count, id, of)
	}
}

func TestPipelineStaysOnTheShownProjectWhileItsAgentIsAway(t *testing.T) {
	sc := pipeOnSecondProject(t)
	pipeAgentLeavesSecondProject(t, sc)
	pipeWantShown(t, sc.m, sc.b.ID, 2)
	pipeAgentInSecondProject(t, sc)
	pipeWantShown(t, sc.m, sc.b.ID, 2)
}

func TestPipelineKeyAfterTheAgentLeftStaysOnTheShownProject(t *testing.T) {
	sc := pipeOnSecondProject(t)
	m := sc.m
	press(m, "g")
	pipeAgentLeavesSecondProject(t, sc)
	press(m, "j")
	m.View()
	pipeWantShown(t, m, sc.b.ID, 2)
	press(m, "[")
	m.View()
	pipeWantShown(t, m, sc.a.ID, 1)
	press(m, "]")
	m.View()
	pipeWantShown(t, m, sc.a.ID, 1)
}

func TestPipelineClearsTheSelectionWhenTheShownProjectIsGone(t *testing.T) {
	sc := pipeOnSecondProject(t)
	m := sc.m
	press(m, "g")
	press(m, "j")
	if err := sc.ws.RemoveProject(sc.b.ID); err != nil {
		t.Fatal(err)
	}
	pipeAgentLeavesSecondProject(t, sc)
	press(m, "j")
	m.View()
	pipeWantShown(t, m, sc.a.ID, 1)
	if strings.Contains(m.notice, "not on the diagram") {
		t.Errorf("project %s notice %q", m.pipe.project, m.notice)
	}
}
