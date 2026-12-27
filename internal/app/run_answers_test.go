package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func realRun(t *testing.T) *pauseEnv {
	t.Helper()
	p := newPauseEnv(t)
	p.T = t
	was := outcomeFromText
	outcomeFromText = func(_ *Model, it *pauseItem, refused string) agentops.Outcome {
		t.Errorf("a line was read to learn about %s (%q)", it.name, refused)
		return agentops.Outcome{}
	}
	t.Cleanup(func() { outcomeFromText = was })
	p.pauseOf(t, "boss", "spec", "solo")
	return p
}

func TestARealRunNeverReadsALine(t *testing.T) {
	p := realRun(t)
	clock := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	p.m.one.now = func() time.Time { return clock }
	tries := 0
	holder(t, func(id string) (string, bool) {
		if id != "sess-solo" {
			return "", false
		}
		tries++
		return "a process with no session file yet", false
	})
	p.onHeading()
	pauseFlow(p.m, pressCmd(p.m, "y"))
	endRun(t, p, func() { clock = clock.Add(3 * time.Second) })
	if tries != 2 || !p.node("solo").Paused || p.node("boss").Paused || p.node("spec").Paused {
		t.Errorf("solo tried %d times (want 2); paused: boss %v spec %v solo %v\n%s", tries, p.node("boss").Paused, p.node("spec").Paused, p.node("solo").Paused, closeLogText(p.m))
	}
}

func TestTheSecondLookBringsBackWhatAnotherWindowLetGo(t *testing.T) {
	p := realRun(t)
	clock := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	p.m.one.now = func() time.Time { return clock }
	claim, err := workspace.Open(p.m.ws.Home()).LockRestore("sess-solo")
	if err != nil {
		t.Fatal(err)
	}
	p.onHeading()
	pauseFlow(p.m, pressCmd(p.m, "y"))
	waited := false
	endRun(t, p, func() {
		if !waited && strings.Contains(p.m.notice, "solo (another window is bringing it back)") {
			waited = true
			claim.Release()
		}
		if waited {
			clock = clock.Add(3 * time.Second)
		}
	})
	if !waited || p.node("solo").Paused || !strings.HasPrefix(p.m.notice, "Brought back 3 of 3") {
		t.Errorf("waited %v, solo paused %v, notice %q\n%s", waited, p.node("solo").Paused, p.m.notice, closeLogText(p.m))
	}
}

func TestARealPauseRunNeverReadsALine(t *testing.T) {
	was, wasTick := outcomeFromText, pauseTickCmd
	outcomeFromText = func(_ *Model, it *pauseItem, refused string) agentops.Outcome {
		t.Errorf("a line was read to learn about %s (%q)", it.name, refused)
		return agentops.Outcome{}
	}
	pauseTickCmd = func(*pauseBatch) tea.Cmd { return nil }
	t.Cleanup(func() { outcomeFromText, pauseTickCmd = was, wasTick })
	p := &pauseEnv{closeEnv: newCloseEnv(t), T: t}
	p.onHeading()
	pauseFlow(p.m, pressCmd(p.m, "y"))
	endRun(t, p, func() {})
	if log := closeLogText(p.m); !strings.Contains(log, "spec: the agent Arbor started had already ended") {
		t.Errorf("the log does not give spec's own reason:\n%s", log)
	}
}

func TestARunSaysTheWordsItReadBefore(t *testing.T) {
	const lead, tail = "Not resumed: ", ". It stays paused"
	back := func(o agentops.Outcome) agentops.Outcome { o.Kind = agentops.NotBack; return o }
	for _, o := range []agentops.Outcome{
		back(agentops.Outcome{Lead: lead, Name: "solo", Reason: "tmux said no", Tail: tail}),
		back(agentops.Outcome{Lead: lead, Name: "solo", Reason: "tmux said no.", Tail: tail}),
		back(agentops.Outcome{Lead: lead, Name: "solo", Reason: "boom. The worktree folder was put back at /x", Tail: "." + agentops.ResumeMayHaveStarted}),
		back(agentops.Outcome{Lead: lead, Name: "solo", Reason: "gone", Tail: ". It stays stopped"}),
		back(agentops.Outcome{Lead: lead, Name: "solo", Reason: "it is running already, in tmux session x: look there."}),
		back(agentops.Outcome{Lead: lead, Reason: "Arbor has no conversation id for it", Tail: tail}),
		back(agentops.Outcome{Reason: "This needs a project folder."}),
		back(agentops.Outcome{Name: "solo", Reason: "its terminal is gone"}),
		back(agentops.Outcome{Name: "solo", Reason: "is being brought back", Refusal: agentops.ClaimedHere}),
		back(agentops.Outcome{Name: "solo", Reason: agentops.BeingBroughtBackElsewhere, Refusal: agentops.ClaimedElsewhere}),
		back(agentops.Outcome{Lead: lead, Name: "solo", Reason: conversationRefusal("process 7", true), Refusal: agentops.ConversationRuns, Tail: tail}),
		back(agentops.Outcome{Lead: lead, Name: "solo", Reason: conversationRefusal("process 7", false), Refusal: agentops.ConversationUnclear, Tail: tail}),
		{Kind: agentops.StartUnclear, Name: "solo", Reason: "Arbor can't tell whether it started"},
		{Kind: agentops.CameBack, Lead: "Resumed ", Name: "solo", Tail: " in ~/x"},
		{},
	} {
		for _, named := range []string{"solo", "solo-2", "my solo", "branch: add b"} {
			if o.Name != "" {
				o.Name = named
			}
			said := o.Sentence()
			if got, want := resumeWhy(o, "solo"), resumeNotBackWhy(said, "solo"); got != want {
				t.Errorf("%q: the run says %q, it read %q", said, got, want)
			}
			if got, want := resumeLooksAgain(o.Refusal), resumeRetryable(said); got != want {
				t.Errorf("%q: looked at again %v, was %v", said, got, want)
			}
		}
	}
	for _, o := range []agentops.Outcome{
		{Kind: agentops.NotPaused, Lead: "Not paused: ", Name: "solo", Reason: "it had already ended."},
		{Kind: agentops.NotPaused, Lead: "Not paused: ", Reason: "git said no. solo keeps running"},
		{Kind: agentops.NotPaused, Reason: "Not paused, as it could not be resumed later: no id"},
		{Kind: agentops.WasPaused, Lead: "Paused ", Name: "solo", Tail: ": the agent was stopped"},
		{},
	} {
		for _, named := range []string{"solo", "solo-2", "my solo"} {
			if o.Name != "" {
				o.Name = named
			}
			if got, want := pauseWhy(o, "solo"), pauseNotPausedWhy(o.Sentence(), "solo"); got != want {
				t.Errorf("%q: the run says %q, it read %q", o.Sentence(), got, want)
			}
		}
	}
}
