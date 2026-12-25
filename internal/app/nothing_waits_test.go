package app

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func wordPRs(t *testing.T, m *Model, projectID string, n int) inboxview.PRResult {
	t.Helper()
	now := m.oneNow()
	res := inboxview.PRResult{At: now, Flow: true, Repos: map[string]string{projectID: "o/web"}}
	for i := 0; i < n; i++ {
		num := strconv.Itoa(21 + i)
		head := strings.Repeat("a", 40)
		var pull pipeline.GHPull
		if err := json.Unmarshal([]byte(`{"number":`+num+`,"headRefOid":"`+head+`","commits":[{"oid":"`+head+`","committedDate":"2026-01-02T05:00:00Z"}],"reviews":[{"state":"APPROVED","authorAssociation":"OWNER","commit":{"oid":"`+head+`"},"submittedAt":"2026-01-02T06:00:00Z"}]}`), &pull); err != nil {
			t.Fatal(err)
		}
		res.PRs = append(res.PRs, inboxview.PR{Repo: "o/web", Number: 21 + i, Title: "ready", URL: "https://github.com/o/web/pull/" + num, HeadRef: "ready-" + num, ProjectID: projectID, Updated: now.Add(-time.Hour), Pull: &pull})
	}
	return res
}

func quietWaitScene(t *testing.T) *keyScene {
	t.Helper()
	sc := oneSceneKeys(t, 80, 30)
	sc.listing(working("ag000001", "bg-one", sc.a.Path))
	sc.poll(t)
	return sc
}

func TestHomeAndPipelineSayWhatWaitsOnYourWord(t *testing.T) {
	sc := quietWaitScene(t)
	m := sc.m
	if got := m.homeView().Needs; got != "nothing needs you" {
		t.Fatalf("with nothing waiting Home says %q", got)
	}
	feed(m, command(m, "pipeline"))
	read := wordPRs(t, m, sc.a.ID, 4)
	m.inboxUpdate(inboxPRsMsg{res: read})
	if got := m.pipelineText(120, 34); !strings.Contains(got, "4 pull requests wait for your word") || strings.Contains(got, "nothing waits") {
		t.Errorf("page:\n%s", got)
	}
	if got := m.pipelineText(80, 24); !strings.Contains(got, "wait for your word") || strings.Contains(got, "nothing waits") {
		t.Errorf("narrow page:\n%s", got)
	}
	want := "no agent needs you · 4 in the inbox"
	if got := m.homeView().Needs; got != want {
		t.Errorf("Home says %q, want %q", got, want)
	}
	plain := read
	plain.Flow = false
	plain.PRs = append([]inboxview.PR(nil), read.PRs...)
	for i := range plain.PRs {
		plain.PRs[i].Pull = nil
	}
	m.inboxUpdate(inboxPRsMsg{res: plain})
	if got := m.homeView().Needs; got != want {
		t.Errorf("after a plain read Home says %q, want %q", got, want)
	}
}

func TestHomeCountsARequestAsNeedingYou(t *testing.T) {
	sc := quietWaitScene(t)
	m := sc.m
	m.inbox.Requests = []inboxview.Item{{Kind: inboxview.KindRequest, ID: "r", ProjectID: sc.a.ID, Title: "a specialist", RequestID: "req-1"}}
	if got, want := m.homeView().Needs, "1 request needs you: a specialist"; got != want {
		t.Errorf("Home says %q, want %q", got, want)
	}
}

func plainRead(read inboxview.PRResult) inboxview.PRResult {
	plain := read
	plain.Flow = false
	plain.PRs = append([]inboxview.PR(nil), read.PRs...)
	for i := range plain.PRs {
		plain.PRs[i].Pull = nil
	}
	return plain
}

func TestACommentOnAPRAtYourWordKeepsItWaitingUntilAReadShowsOtherwise(t *testing.T) {
	sc := quietWaitScene(t)
	m := sc.m
	feed(m, command(m, "pipeline"))
	read := wordPRs(t, m, sc.a.ID, 1)
	m.inboxUpdate(inboxPRsMsg{res: read})
	press(m, "esc")
	want := "no agent needs you · 1 in the inbox"
	commented := plainRead(read)
	commented.PRs[0].Updated = commented.PRs[0].Updated.Add(time.Minute)
	m.inboxUpdate(inboxPRsMsg{res: commented})
	if got := m.homeView().Needs; got != want {
		t.Errorf("after a comment Home says %q, want %q", got, want)
	}
	failed := commented
	failed.PRs, failed.Unsure = nil, map[string]bool{"o/web": true}
	m.inboxUpdate(inboxPRsMsg{res: failed})
	if got := m.homeView().Needs; got != "1 pull request waits for your word" {
		t.Errorf("after a list that failed Home says %q", got)
	}
	closed := commented
	closed.PRs = nil
	m.inboxUpdate(inboxPRsMsg{res: closed})
	if got := m.homeView().Needs; got != "nothing needs you" {
		t.Errorf("after it closed Home says %q", got)
	}
	m.inboxUpdate(inboxPRsMsg{res: read})
	moved := wordPRs(t, m, sc.a.ID, 1)
	moved.PRs[0].Pull.Reviews = nil
	m.inboxUpdate(inboxPRsMsg{res: moved})
	m.inboxUpdate(inboxPRsMsg{res: plainRead(moved)})
	if got := m.homeView().Needs; got != "no agent needs you · 1 in the inbox" {
		t.Errorf("after it left your word Home says %q", got)
	}
}

func TestAPRWhoseAgentAskedStillWaitsOnceItStops(t *testing.T) {
	sc := quietWaitScene(t)
	m := sc.m
	asks := blocked("ag000002", "needy", sc.a.Path)
	sc.listing(asks)
	sc.poll(t)
	feed(m, command(m, "pipeline"))
	read := wordPRs(t, m, sc.a.ID, 1)
	m.pipe.branches = map[string]pipeBranch{sc.a.Path: {branch: read.PRs[0].HeadRef, top: sc.a.Path}}
	m.inboxUpdate(inboxPRsMsg{res: read})
	if f := m.pipelineFacts(); len(f.Agents) == 0 || f.Agents[0].State != pipeline.StateNeedsYou || f.Agents[0].Branch != read.PRs[0].HeadRef {
		t.Fatalf("the agent asking on the pull request's branch was not set up: %+v", f.Agents)
	}
	press(m, "esc")
	m.inboxUpdate(inboxPRsMsg{res: plainRead(read)})
	sc.listing(working("ag000002", "needy", sc.a.Path))
	sc.poll(t)
	if got, want := m.homeView().Needs, "no agent needs you · 1 in the inbox"; got != want {
		t.Errorf("Home says %q, want %q", got, want)
	}
}
