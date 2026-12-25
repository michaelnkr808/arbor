package app

import (
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func needWords(n int) string {
	if n == 1 {
		return "1 needs you"
	}
	return strconv.Itoa(n) + " need you"
}

func TestALeadsRequestCountsAsNeedingYouEverywhere(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	agents := len(m.needsNames())
	if agents == 0 {
		t.Fatal("no agent waits in the scene")
	}
	askFor(t, sc, "lit", m.oneNow())
	refreshRequests(m)
	want := len(m.pipelineNeeds())
	if want != agents+1 {
		t.Fatalf("the Pipeline page counts %d, want %d", want, agents+1)
	}
	if got := bottomLine(m); !strings.Contains(got, needWords(want)) {
		t.Errorf("the list's line: %q, want %q", got, needWords(want))
	}
	if need, _, _ := m.waitingCounts(); need != want {
		t.Errorf("arbor waiting counts %d, want %d", need, want)
	}
	tabFeed(m)
	refreshRequests(m)
	if got := inboxNeedsCount(m.inboxItems()); got != want {
		t.Errorf("the inbox counts %d, want %d", got, want)
	}
	press(m, "tab")
	pressDrawn(m, "~")
	if v := m.homeView(); !v.NeedsYou || !strings.HasPrefix(v.Needs, needWords(want)) {
		t.Errorf("Home says %q, want %q", v.Needs, needWords(want))
	}
	if got := m.oneNeedsCount(); got != want {
		t.Errorf("a page's line counts %d, want %d", got, want)
	}
}

func TestHomeNamesARequestAndWGoesToIt(t *testing.T) {
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	m := e.m
	if err := m.ws.SetProjectLead(e.a.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	ask := func(name string) {
		if _, err := m.ws.AskWorker(workspace.WorkerAsk{ProjectID: e.a.ID, Asker: "boss", Name: name, Program: "codex", Task: "read the paper"}, m.oneNow()); err != nil {
			t.Fatal(err)
		}
		refreshRequests(m)
	}
	ask("lit")
	if len(m.pipelineNeeds()) != 1 {
		t.Fatalf("the Pipeline page counts %d", len(m.pipelineNeeds()))
	}
	pressDrawn(m, "~")
	if v := m.homeView(); !v.NeedsYou || !strings.HasPrefix(v.Needs, "1 request needs you: ") || !strings.Contains(v.Needs, "lit") {
		t.Errorf("Home says %q", v.Needs)
	}
	m.notice = ""
	press(m, "W")
	onRequest := func(where, id, count string) {
		t.Helper()
		m.View()
		it, ok := m.inbox.Selected(m.inboxItems())
		if !m.inboxShowing() || !ok || it.RequestID != id || !strings.HasPrefix(m.notice, count) {
			t.Errorf("%s: inbox %v, on %q (want %q), notice %q", where, m.inboxShowing(), it.RequestID, id, m.notice)
		}
	}
	first := m.inbox.Requests[0].RequestID
	onRequest("W on Home", first, "1 of 1 request waiting")
	press(m, "W")
	onRequest("W in the inbox", first, "1 of 1 request waiting")
	press(m, "tab")
	pressDrawn(m, ",")
	press(m, "W")
	onRequest("W in Settings", first, "1 of 1 request waiting")
	press(m, "tab")
	press(m, "W")
	onRequest("W on the list", first, "1 of 1 request waiting")
	press(m, "tab")
	m.waitJump()
	onRequest("arbor next", first, "1 of 1 request waiting")

	ask("lat")
	var ids []string
	for _, it := range m.inboxItems() {
		if it.Kind == inboxview.KindRequest {
			ids = append(ids, it.RequestID)
		}
	}
	press(m, "tab")
	press(m, "W")
	onRequest("the first of two", ids[0], "1 of 2 requests waiting")
	press(m, "W")
	onRequest("the second of two", ids[1], "2 of 2 requests waiting")
	press(m, "W")
	onRequest("back to the first", ids[0], "1 of 2 requests waiting")
}

func TestWGoesOnToTheRequestsAfterTheWaitingAgents(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	askFor(t, sc, "lit", m.oneNow())
	refreshRequests(m)
	agents := len(m.agents.NextUpRows())
	if agents == 0 || len(m.requestItems()) != 1 {
		t.Fatalf("%d agents and %d requests wait", agents, len(m.requestItems()))
	}
	for round := range 2 {
		for i := range agents {
			press(m, "W")
			if it, _ := m.inbox.Selected(m.inboxItems()); !strings.Contains(m.notice, " of "+strconv.Itoa(agents)+" waiting") || m.inbox.Open && it.Kind == inboxview.KindRequest {
				t.Fatalf("round %d, press %d: notice %q", round, i+1, m.notice)
			}
		}
		press(m, "W")
		if it, ok := m.inbox.Selected(m.inboxItems()); !m.inboxShowing() || !ok || it.Kind != inboxview.KindRequest {
			t.Fatalf("round %d: after the agents W is on %+v, notice %q", round, it, m.notice)
		}
	}
}
