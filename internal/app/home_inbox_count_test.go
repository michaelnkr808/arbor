package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestHomeCountsTheInboxWithoutThePipelinePage(t *testing.T) {
	sc := quietWaitScene(t)
	m := sc.m
	m.inboxUpdate(inboxPRsMsg{res: plainRead(wordPRs(t, m, sc.a.ID, 4))})
	if got := screenText(m); !strings.Contains(got, "inbox 4") {
		t.Fatalf("the top line has no count:\n%s", got)
	}
	if got, want := m.homeView().Needs, "no agent needs you · 4 in the inbox"; got != want {
		t.Errorf("Home says %q, want %q", got, want)
	}
}

func TestHomeMakesNoClaimBeforeTheFirstAgentPoll(t *testing.T) {
	m := homeEnvAt(t, keys.DefaultSettings(), 160, 45).m
	m.inboxLive = true
	if m.agents.PollNow() == nil {
		t.Fatal("no list call started")
	}
	if got := m.homeView().Needs; got != "" {
		t.Errorf("before the first agent poll Home says %q", got)
	}
}

func TestHomeMakesNoClaimWhileTheFirstInboxReadRuns(t *testing.T) {
	sc := quietWaitScene(t)
	m := sc.m
	m.inboxLive = true
	sc.poll(t)
	if !m.inbox.PRsPolling() {
		t.Fatal("the agents poll did not start a read")
	}
	if got := m.homeView().Needs; got != "" {
		t.Errorf("while the first read runs Home says %q", got)
	}
	m.inbox.TakePRs(inboxview.PRResult{At: m.oneNow()})
	m.inbox.TakeFlags(nil, "")
	if got := m.homeView().Needs; got != "nothing needs you" {
		t.Errorf("after the read Home says %q", got)
	}
}

func TestHomeIsNotBlankWhenNoListCallRuns(t *testing.T) {
	m := homeEnvAt(t, keys.DefaultSettings(), 160, 45).m
	m.inboxLive = true
	t.Setenv("PATH", t.TempDir())
	setClaudeAvailable(t, false)
	m.agents.Claude().Bin = filepath.Join(t.TempDir(), "nope")
	if m.agents.PollNow() != nil {
		t.Fatal("a list call started with no program installed")
	}
	if got := m.homeView().Needs; got != "nothing needs you" {
		t.Errorf("with no program installed Home says %q", got)
	}
}

func TestAPRThatLeftYourWordIsNoLongerCountedAsWaiting(t *testing.T) {
	sc := quietWaitScene(t)
	m := sc.m
	m.inboxUpdate(inboxPRsMsg{res: wordPRs(t, m, sc.a.ID, 1)})
	if got := m.pullsAtWord(); got != 1 {
		t.Fatalf("at your word: %d", got)
	}
	moved := wordPRs(t, m, sc.a.ID, 1)
	moved.PRs[0].Pull.Reviews = nil
	m.inboxUpdate(inboxPRsMsg{res: moved})
	m.inboxUpdate(inboxPRsMsg{res: plainRead(moved)})
	if got := m.pullsAtWord(); got != 0 {
		t.Errorf("after it left your word, still at your word: %d", got)
	}
}

func TestHomeGivesTheInboxCountBesideAgentsARestartStopped(t *testing.T) {
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	m := e.m
	n, _ := stoppedAgent(t, m)
	n.StoppedByRestart = false
	for i := 0; i < 6 && !n.StoppedByRestart; i++ {
		e.poll(t)
	}
	m.inboxUpdate(inboxPRsMsg{res: inboxview.PRResult{At: m.oneNow(), PRs: []inboxview.PR{{Repo: "o/web", Number: 1, Title: "one", URL: "https://github.com/o/web/pull/1"}}}})
	if got, want := m.homeView().Needs, "1 agent stopped by a restart · R restores it · 1 in the inbox"; got != want {
		t.Errorf("Home says %q, want %q", got, want)
	}
}
