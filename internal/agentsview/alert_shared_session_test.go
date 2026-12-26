package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/notify"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type sharedSession struct {
	*askRig
	first, second string
}

func newSharedSession(t *testing.T, first, second string) *sharedSession {
	t.Helper()
	r := &sharedSession{askRig: newAskRig(t, first), first: first, second: second}
	r.reopen()
	return r
}

func (r *sharedSession) reopen() {
	r.s.notify = notifyState{Notifier: &notify.Notifier{}, Now: time.Now, StartedAt: time.Now().Add(-time.Hour), Cfg: workspace.DefaultNotifyConfig()}
}

func (r *sharedSession) agent(id, pane string, proc int, screen string) CodexPane {
	r.id = id
	p := r.pane(screen, "80x24")
	p.PaneID, p.proc = pane, proc
	return p
}

func (r *sharedSession) alerts(polls int, panes ...CodexPane) int {
	r.t.Helper()
	msg := ClaudePollMsg{At: time.Now(), Codex: CodexResult{Ok: true}, OpenCode: CodexResult{Ok: true}, Basic: CodexResult{Ok: true}}
	for _, p := range panes {
		switch k := programs.ByRuntime(p.Runtime); {
		case k.IsCodex():
			msg.Codex.Panes = append(msg.Codex.Panes, p)
		case k.IsOpenCode():
			msg.OpenCode.Panes = append(msg.OpenCode.Panes, p)
		default:
			msg.Basic.Panes = append(msg.Basic.Panes, p)
		}
	}
	n := 0
	for range polls {
		r.s.handlePoll(msg)
		for _, ev := range r.s.notify.Pending {
			if ev.Kind == common.EventNeedsYou {
				n++
			}
		}
		r.s.notify.Pending = nil
	}
	return n
}

func (r *sharedSession) released(p CodexPane) {
	r.t.Helper()
	if err := r.s.host.Workspace().UpdateAlerted(time.Now(), func(waits map[string]workspace.Alerted) {
		clear(waits)
		waits[programs.ByRuntime(p.Runtime).RowKey(p.Name)] = workspace.Alerted{Began: p.Created.Unix(), At: time.Now()}
	}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *sharedSession) kept(p CodexPane) workspace.Alerted {
	r.t.Helper()
	waits, err := r.s.host.Workspace().Alerted()
	if err != nil {
		r.t.Fatal(err)
	}
	return waits[programs.ByRuntime(p.Runtime).RowKey(p.Name)]
}

func TestAReleasedEntryIsBroughtUpToDateOnceWithoutAnAlert(t *testing.T) {
	for _, id := range askPrograms {
		r := newSharedSession(t, id, id)
		asks := r.agent(id, "%7", 70, askScreen(t, id, "go test ./..."))
		r.released(asks)
		wantRings(t, id+", opened", []int{r.alerts(1, asks)}, 0)
		if got := r.kept(asks); got.PID != 70 || got.Pane != "%7" {
			t.Errorf("%s: the entry still says %+v", id, got)
		}
		r.released(asks)
		wantRings(t, id+", an older window wrote its own entry", []int{r.alerts(3, asks)}, 0)
		if got := r.kept(asks); got.PID != 0 {
			t.Errorf("%s: written again over the other window's entry: %+v", id, got)
		}
	}
}

func TestANewAgentIsNotTakenForTheOneOfAReleasedEntry(t *testing.T) {
	for _, id := range askPrograms {
		r := newSharedSession(t, id, id)
		asks := r.agent(id, "%7", 70, askScreen(t, id, "go test ./..."))
		r.released(asks)
		again, later := asks, asks
		again.proc = 71
		later.PaneID, later.proc, later.Created = "%9", 90, time.Now().Add(time.Hour)
		wantRings(t, id+", restarted in its pane, then under its name", []int{r.alerts(3, asks), r.alerts(3, again), r.alerts(3, later)}, 0, 1, 1)
		r.released(asks)
		r.reopen()
		wantRings(t, id+", restarted under its name while Arbor was closed", []int{r.alerts(3, later)}, 1)
	}
}

func TestAReleasedEntryGoneFromTheFileStillCounts(t *testing.T) {
	for _, id := range askPrograms {
		r := newSharedSession(t, id, id)
		asks := r.agent(id, "%7", 70, askScreen(t, id, "go test ./..."))
		r.released(asks)
		unread := asks
		unread.proc = 0
		got := []int{r.alerts(2, unread)}
		if err := r.s.host.Workspace().UpdateAlerted(time.Now(), func(waits map[string]workspace.Alerted) { clear(waits) }); err != nil {
			t.Fatal(err)
		}
		wantRings(t, id, append(got, r.alerts(3, asks)), 0, 0)
	}
}

func TestAnAlertRaisedWhileAReleasedEntryIsBroughtUpToDateIsHeardOnce(t *testing.T) {
	for _, id := range askPrograms {
		r := newSharedSession(t, id, id)
		asks := r.agent(id, "%7", 70, askScreen(t, id, "go test ./..."))
		starts := r.agent(id, "%7", 70, "")
		r.released(asks)
		wantRings(t, id, []int{r.alerts(5, starts), r.alerts(1, asks), r.alerts(3, asks)}, 0, 1, 0)
		if got := r.kept(asks); got.PID != 70 {
			t.Errorf("%s: the entry still says %+v", id, got)
		}
	}
}

func eachSharedSession(t *testing.T, run func(t *testing.T, r *sharedSession)) {
	for _, first := range askPrograms {
		for _, second := range askPrograms {
			if first != second {
				t.Run(first+"+"+second, func(t *testing.T) { run(t, newSharedSession(t, first, second)) })
			}
		}
	}
}

func TestAnotherProgramInTheSameSessionDoesNotRepeatAnAlert(t *testing.T) {
	eachSharedSession(t, func(t *testing.T, r *sharedSession) {
		asks := r.agent(r.first, "%7", 70, askScreen(t, r.first, "go test ./..."))
		works := r.agent(r.second, "%8", 80, askWorking[r.second])
		waits := r.agent(r.second, "%8", 80, askScreen(t, r.second, "rm -r build"))
		got := []int{r.alerts(3, asks), r.alerts(3, asks, works), r.alerts(3, asks), r.alerts(3, asks, waits), r.alerts(3, asks)}
		wantRings(t, "alone, another opens, closes, opens asking, closes", got, 1, 0, 0, 1, 0)
	})
}

func TestANewAgentBesideAnotherProgramInTheSameSessionAlerts(t *testing.T) {
	eachSharedSession(t, func(t *testing.T, r *sharedSession) {
		asks := r.agent(r.first, "%7", 70, askScreen(t, r.first, "go test ./..."))
		waits := r.agent(r.second, "%8", 80, askScreen(t, r.second, "rm -r build"))
		r.alerts(3, asks, waits)
		asks.proc = 71
		first := r.alerts(3, asks, waits)
		waits.proc = 81
		wantRings(t, "a new process of the first, then of the second", []int{first, r.alerts(3, asks, waits)}, 1, 1)
	})
}

func TestFailedProcessReadsRightAfterReopeningDoNotAlertAgain(t *testing.T) {
	for _, id := range askPrograms {
		r := newSharedSession(t, id, id)
		asks := r.agent(id, "%7", 70, askScreen(t, id, "go test ./..."))
		told := r.alerts(3, asks)
		r.reopen()
		unread := asks
		unread.proc, unread.Created = 0, asks.Created.Add(-time.Hour)
		wantRings(t, id, []int{told, r.alerts(3, unread), r.alerts(3, asks)}, 1, 0, 0)
	}
}
