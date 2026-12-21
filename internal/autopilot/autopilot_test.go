package autopilot

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// rig is one Arbor home with a fake tmux: two agents, the target in pane %1
// and another one in pane %2, a clock the test moves, and a record of
// everything typed and paused.
type rig struct {
	t      *testing.T
	home   string
	now    time.Time
	panes  []Pane
	ready  bool // the target sits at its input line (Send types)
	sent   []string
	texts  []string
	paused []string
	usage  map[string]workspace.UsageFigure
	agents map[string]Agent
	busy   bool // a background command runs under the target's Claude
	// The usage refresh: refreshes counts the runs, refreshTo is the weekly
	// figure it saves, refreshDue says the claim is due.
	refreshes   int
	refreshTo   float64
	refreshDue  bool
	onSend      func() // runs inside Send, before it types
	sendErr     error
	refreshHook func() // runs inside Refresh
}

var lead = Target{Name: "the lead", Session: "lead", Pane: "%1", PanePID: 100, ClaudePID: 101, SessionID: "conv-1", Cwd: "/work/proj", ProjectID: "p1"}

func newRig(t *testing.T) *rig {
	t.Helper()
	return &rig{
		t: t, home: t.TempDir(), now: time.Date(2026, 11, 24, 23, 0, 0, 0, time.Local), ready: true,
		panes: []Pane{{Session: "lead", ID: "%1", PID: 100}, {Session: "other", ID: "%2", PID: 200}},
		agents: map[string]Agent{ // by pane id
			"%1": {Listed: true, State: "working", SessionID: "conv-1", PID: 101},
			"%2": {Listed: true, State: "idle", SessionID: "conv-2", PID: 201},
		},
	}
}

func (g *rig) deps() Deps {
	return Deps{
		Store: Store{Home: g.home},
		Now:   func() time.Time { return g.now },
		Panes: func(context.Context) ([]Pane, error) { return append([]Pane(nil), g.panes...), nil },
		Send: func(_ context.Context, t Target, text string) error {
			if g.onSend != nil {
				g.onSend()
			}
			if !g.ready {
				return errors.New("not at its input line")
			}
			g.sent = append(g.sent, t.Pane)
			g.texts = append(g.texts, text)
			return g.sendErr
		},
		Pause: func(_ context.Context, session, pane string, pid int) error {
			g.paused = append(g.paused, session+" "+pane)
			return nil
		},
		Usage: func() (map[string]workspace.UsageFigure, error) { return g.usage, nil },
		Busy: func(pid int) []string {
			if g.busy && pid == 101 {
				return []string{"npm run dev"}
			}
			return nil
		},
		ClaimRefresh: func(time.Time) (bool, error) {
			due := g.refreshDue
			g.refreshDue = false
			return due, nil
		},
		Refresh: func(context.Context) error {
			if g.refreshHook != nil {
				g.refreshHook()
			}
			g.refreshes++
			g.usage = usage(g.refreshTo, g.now)
			return nil
		},
	}
}

func (g *rig) runner() *Runner { return NewRunner(g.deps()) }

// start saves a run for the target, as y on the panel does.
func (g *rig) start(until time.Time) State {
	g.t.Helper()
	st, err := Store{Home: g.home}.Start(State{Target: lead, ProjectID: "p1", Project: "proj", Until: until, Log: LogPath(lead.Cwd, g.now)}, g.now)
	if err != nil {
		g.t.Fatal(err)
	}
	return st
}

func (g *rig) tick(r *Runner) Report {
	return r.Tick(context.Background(), g.agents, Config{HardCeiling: 90})
}

func (g *rig) set(state, last string) {
	a := g.agents["%1"]
	a.State, a.Last = state, last
	g.agents["%1"] = a
}

func (g *rig) count(prefix string) int {
	n := 0
	for _, text := range g.texts {
		if strings.HasPrefix(text, prefix) {
			n++
		}
	}
	return n
}

const (
	briefWords = "[Autopilot, typed by Arbor for the owner]"
	nudgeWords = "[Autopilot, typed by Arbor] The owner is still away"
	wrapWords  = "[Autopilot, typed by Arbor] Time to stop"
)

// briefed starts a run and lets the first round type the brief.
func (g *rig) briefed(r *Runner, until time.Time) {
	g.t.Helper()
	g.start(until)
	g.tick(r)
	if g.count(briefWords) != 1 {
		g.t.Fatalf("the brief was not typed once: %q", g.texts)
	}
}

// run moves the clock a minute at a time for d, one round each minute, with
// the target idle the whole time.
func (g *rig) runIdle(r *Runner, d time.Duration) {
	g.set("idle", "Should I go on with the refactor?")
	for end := g.now.Add(d); g.now.Before(end); {
		g.now = g.now.Add(time.Minute)
		g.tick(r)
	}
}

func load(t *testing.T, home string) State {
	t.Helper()
	st, err := Store{Home: home}.Load()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// Only the target's pane is ever typed into, even with another agent idle
// next to it the whole night.
func TestOnlyTheTargetIsEverTypedInto(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.briefed(r, g.now.Add(5*time.Hour))
	g.runIdle(r, 6*time.Hour)
	if len(g.sent) < 3 {
		t.Fatalf("too few messages to prove anything: %q", g.texts)
	}
	for _, pane := range g.sent {
		if pane != "%1" {
			t.Fatalf("typed into %s, not the target's pane: %q", pane, g.sent)
		}
	}
	if g.count(wrapWords) != 1 {
		t.Errorf("the wrap-up was not typed once: %d", g.count(wrapWords))
	}
}

// A nudge comes only after IdleFor idle, never closer than NudgeEvery to the
// last, and never more than NudgeCap in a run. Working and a question on the
// screen are never nudged.
func TestNudgeRateLimitAndCap(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.briefed(r, time.Time{})
	// Working, then a question on screen: no nudge however long.
	for _, state := range []string{"working", "needs-you"} {
		g.set(state, "")
		for range 30 {
			g.now = g.now.Add(time.Minute)
			g.tick(r)
		}
		if n := g.count(nudgeWords); n != 0 {
			t.Fatalf("%s: %d nudges", state, n)
		}
	}
	// Idle: the first nudge after IdleFor, not before.
	g.set("idle", "Which way should I go?")
	g.now = g.now.Add(time.Minute)
	g.tick(r)
	g.now = g.now.Add(IdleFor - time.Minute)
	g.tick(r)
	if n := g.count(nudgeWords); n != 0 {
		t.Fatalf("nudged after %v idle", IdleFor-time.Minute)
	}
	g.now = g.now.Add(time.Minute)
	g.tick(r)
	if n := g.count(nudgeWords); n != 1 {
		t.Fatalf("no nudge after %v idle: %d", IdleFor, n)
	}
	// Still idle: the next one waits NudgeEvery.
	first := g.now
	for g.now.Sub(first) < NudgeEvery-time.Minute {
		g.now = g.now.Add(time.Minute)
		g.tick(r)
	}
	if n := g.count(nudgeWords); n != 1 {
		t.Fatalf("a second nudge within %v: %d", NudgeEvery, n)
	}
	g.now = g.now.Add(time.Minute)
	g.tick(r)
	if n := g.count(nudgeWords); n != 2 {
		t.Fatalf("no second nudge after %v: %d", NudgeEvery, n)
	}
	// All night idle: never more than the cap.
	g.runIdle(r, 24*time.Hour)
	if n := g.count(nudgeWords); n != NudgeCap {
		t.Fatalf("%d nudges in a night, want the cap %d", n, NudgeCap)
	}
	st := load(t, g.home)
	if st.Nudges != NudgeCap || !st.CapSaid || st.Phase != PhaseOn {
		t.Errorf("state after the cap: %+v", st)
	}
}

// A nudge is not counted when it could not be typed, and is tried again
// after RetryAfter, not every round.
func TestNudgeNotReadyIsRetriedLater(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.briefed(r, time.Time{})
	g.set("idle", "?")
	g.now = g.now.Add(IdleFor + time.Minute)
	g.tick(r) // idle seen
	g.ready = false
	g.now = g.now.Add(IdleFor)
	g.tick(r)
	g.ready = true
	g.now = g.now.Add(RetryAfter / 2)
	g.tick(r)
	if n := g.count(nudgeWords); n != 0 {
		t.Fatalf("retried before RetryAfter: %d", n)
	}
	g.now = g.now.Add(RetryAfter)
	g.tick(r)
	if n, st := g.count(nudgeWords), load(t, g.home); n != 1 || st.Nudges != 1 {
		t.Fatalf("after the retry: %d typed, %d counted", n, st.Nudges)
	}
}

// A send whose typing failed after the paste may have gone in: the brief, a
// nudge and the wrap-up are each counted as typed, said once, and never typed
// again by the run.
func TestAMessageThatMayHaveBeenSentIsNeverTypedAgain(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	until := g.now.Add(3 * time.Hour)
	g.start(until)
	g.sendErr = fmt.Errorf("tmux timed out: %w", ErrMaybeSent)
	rep := g.tick(r)
	if g.count(briefWords) != 1 || rep.State.Phase != PhaseOn {
		t.Fatalf("the brief: typed %d, phase %v", g.count(briefWords), rep.State.Phase)
	}
	said := 0
	for _, n := range rep.Notes {
		if strings.Contains(n, "may have been sent") {
			said++
		}
	}
	if said != 1 {
		t.Errorf("notes %q", rep.Notes)
	}
	g.set("idle", "?")
	g.now = g.now.Add(IdleFor + time.Minute)
	g.tick(r)
	g.now = g.now.Add(IdleFor + time.Minute)
	g.tick(r)
	if n, st := g.count(nudgeWords), load(t, g.home); n != 1 || st.Nudges != 1 {
		t.Fatalf("the nudge: typed %d, counted %d", n, st.Nudges)
	}
	g.now = g.now.Add(RetryAfter + time.Minute)
	g.tick(r)
	if g.count(briefWords) != 1 || g.count(nudgeWords) > 1 {
		t.Fatalf("typed again: %q", g.texts)
	}
	g.now = until
	rep = g.tick(r)
	if g.count(wrapWords) != 1 || rep.State.Phase != PhaseEnded {
		t.Fatalf("the wrap-up: typed %d, %+v", g.count(wrapWords), rep.State)
	}
	g.runIdle(r, time.Hour)
	if g.count(wrapWords) != 1 || g.count(briefWords) != 1 {
		t.Errorf("typed again after the end: %q", g.texts)
	}
}

// At the set time: one wrap-up message, the run ends with a log line, and
// nothing is typed after.
func TestStopsAtTheSetTime(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	until := g.now.Add(2 * time.Hour)
	g.briefed(r, until)
	g.set("working", "")
	for g.now.Before(until.Add(-time.Minute)) {
		g.now = g.now.Add(time.Minute)
		if rep := g.tick(r); !rep.Active {
			t.Fatalf("ended before the time: %+v", rep.State)
		}
	}
	if g.count(wrapWords) != 0 {
		t.Fatal("wrap-up before the time")
	}
	g.set("idle", "Done with step 3.")
	g.now = until
	rep := g.tick(r)
	if g.count(wrapWords) != 1 || rep.Active || rep.State.Phase != PhaseEnded {
		t.Fatalf("at the time: wrap-ups %d, report %+v", g.count(wrapWords), rep.State)
	}
	if len(rep.Events) != 1 || !strings.Contains(rep.Events[0], "stop time") {
		t.Errorf("events = %q", rep.Events)
	}
	if len(g.paused) != 0 {
		t.Errorf("paused at a set time: %q", g.paused)
	}
	n := len(g.texts)
	g.runIdle(r, 3*time.Hour)
	if len(g.texts) != n {
		t.Errorf("typed after the stop: %q", g.texts[n:])
	}
}

// At a set time or off, a wrap-up that can't be typed yet (the agent is in
// a long turn) is tried again until it is typed; the run stays watched
// meanwhile and nothing else is typed.
func TestWrapUpKeepsTryingUntilTyped(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	until := g.now.Add(time.Hour)
	g.briefed(r, until)
	g.ready = false
	g.set("working", "")
	for g.now = until; g.now.Before(until.Add(3 * WrapWait)); g.now = g.now.Add(time.Minute) {
		if rep := g.tick(r); !rep.Active || rep.State.Phase != PhaseStopping {
			t.Fatalf("gave up on the wrap-up at %v: %+v", g.now.Sub(until), rep.State)
		}
	}
	g.ready = true
	g.set("idle", "Turn done.")
	rep := g.tick(r)
	if g.count(wrapWords) != 1 || rep.State.Phase != PhaseEnded || !strings.Contains(rep.State.EndWhy, "wrap-up message sent") {
		t.Errorf("after the long turn: wrap-ups %d, %+v", g.count(wrapWords), rep.State)
	}
}

// While a time stop waits to type its wrap-up, a fresh hard stop still
// counts: the stop becomes a pause, given WrapWait for the wrap-up.
func TestHardStopWatchStaysOnWhileWaitingToWrapUp(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	until := g.now.Add(time.Hour)
	g.briefed(r, until)
	g.ready = false
	g.set("working", "")
	g.now = until
	g.tick(r)
	g.now = until.Add(20 * time.Minute)
	g.usage = usage(0.93, g.now)
	g.tick(r)
	if st := load(t, g.home); !st.Pause || st.Phase != PhaseStopping {
		t.Fatalf("the hard stop was not seen while stopping: %+v", st)
	}
	g.now = g.now.Add(WrapWait)
	g.usage = usage(0.93, g.now)
	rep := g.tick(r)
	if len(g.paused) != 1 || rep.State.Phase != PhaseEnded {
		t.Errorf("paused %q, state %+v", g.paused, rep.State)
	}
}

func usage(used float64, seen time.Time) map[string]workspace.UsageFigure {
	return map[string]workspace.UsageFigure{
		"seven_day": {Label: "week", Used: used, SeenAt: seen, ResetsAt: seen.Add(72 * time.Hour)},
		"five_hour": {Label: "5 hours", Used: 0.1, SeenAt: seen},
	}
}

// A fresh weekly figure at the hard stop: wrap-up, then, once the agent is
// idle again, the pause of exactly the target, and the end.
func TestHardStopFreshWrapsUpAndPauses(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.briefed(r, time.Time{})
	g.set("working", "")
	g.usage = usage(0.92, g.now)
	rep := g.tick(r)
	if g.count(wrapWords) != 1 || rep.State.Phase != PhaseStopping || !rep.State.Pause {
		t.Fatalf("at the hard stop: %+v", rep.State)
	}
	if !strings.Contains(g.texts[len(g.texts)-1], "pauses you") {
		t.Errorf("the wrap-up does not say it pauses: %q", g.texts[len(g.texts)-1])
	}
	if len(g.paused) != 0 {
		t.Fatal("paused before the wrap-up was done")
	}
	g.now = g.now.Add(2 * time.Minute)
	g.usage = usage(0.92, g.now)
	g.set("idle", "Committed. Summary written.\n\nAUTOPILOT DONE")
	rep = g.tick(r)
	if len(g.paused) != 1 || g.paused[0] != "lead %1" {
		t.Fatalf("paused = %q, want exactly the target", g.paused)
	}
	if rep.Paused == nil || rep.Paused.Pane != "%1" || rep.Paused.PID != 100 || rep.Paused.Resume != "conv-1" {
		t.Errorf("report's pause = %+v", rep.Paused)
	}
	if rep.State.Phase != PhaseEnded || !strings.Contains(rep.State.EndWhy, "hard stop") || !strings.Contains(rep.State.EndWhy, "paused") {
		t.Errorf("end = %+v", rep.State)
	}
	if len(rep.Events) != 1 {
		t.Errorf("events = %q", rep.Events)
	}
}

// A weekly figure over the hard stop that is stale (or from before the
// window reset, or stamped in the future) stops nothing: the nudges go on.
func TestHardStopStaleFigureStopsNothing(t *testing.T) {
	for name, fig := range map[string]func(now time.Time) map[string]workspace.UsageFigure{
		"old":    func(now time.Time) map[string]workspace.UsageFigure { return usage(0.99, now.Add(-20*time.Minute)) },
		"future": func(now time.Time) map[string]workspace.UsageFigure { return usage(0.99, now.Add(10*time.Minute)) },
		"reset": func(now time.Time) map[string]workspace.UsageFigure {
			u := usage(0.99, now.Add(-time.Minute))
			f := u["seven_day"]
			f.ResetsAt = now.Add(-30 * time.Second)
			u["seven_day"] = f
			return u
		},
		"missing": func(time.Time) map[string]workspace.UsageFigure { return nil },
	} {
		g := newRig(t)
		r := g.runner()
		g.briefed(r, time.Time{})
		g.set("idle", "?")
		for range 40 {
			g.now = g.now.Add(time.Minute)
			g.usage = fig(g.now)
			g.tick(r)
		}
		st := load(t, g.home)
		if st.Phase != PhaseOn || len(g.paused) != 0 || g.count(wrapWords) != 0 {
			t.Errorf("%s figure stopped the run: %+v paused %q", name, st, g.paused)
		}
		if g.count(nudgeWords) == 0 {
			t.Errorf("%s: no nudges", name)
		}
	}
}

// The hard stop before the brief got through ends the run: nothing typed,
// nothing paused (the agent is still doing the owner's own work).
func TestHardStopBeforeTheBriefEndsWithoutPause(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.ready = false
	g.start(time.Time{})
	g.tick(r)
	g.usage = usage(0.95, g.now)
	rep := g.tick(r)
	if len(g.texts) != 0 || len(g.paused) != 0 || rep.State.Phase != PhaseEnded || rep.Paused != nil {
		t.Errorf("typed %q, paused %q, state %+v", g.texts, g.paused, rep.State)
	}
}

// An agent Arbor did not start is wrapped up at the hard stop but never
// paused.
func TestHardStopNeverPausesAnOutsideAgent(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	st := State{Target: lead, Project: "proj", Log: "/work/proj/x.md"}
	st.Target.Outside = true
	if _, err := (Store{Home: g.home}).Start(st, g.now); err != nil {
		t.Fatal(err)
	}
	g.tick(r)
	g.usage = usage(0.95, g.now)
	g.tick(r)
	g.now = g.now.Add(WrapWait)
	g.usage = usage(0.95, g.now)
	rep := g.tick(r)
	if len(g.paused) != 0 || rep.State.Phase != PhaseEnded || !strings.Contains(rep.State.EndWhy, "not paused") {
		t.Errorf("outside agent: paused %q, state %+v", g.paused, rep.State)
	}
}

// :autopilot off: one wrap-up on the next round, then nothing more. Off
// before the brief was typed ends the run and types nothing.
func TestOffStopsIt(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.briefed(r, time.Time{})
	st, err := Store{Home: g.home}.Off(g.now)
	if err != nil || st.Phase != PhaseStopping {
		t.Fatalf("off: %+v %v", st, err)
	}
	g.set("idle", "?")
	g.now = g.now.Add(time.Minute)
	rep := g.tick(r)
	if g.count(wrapWords) != 1 || rep.State.Phase != PhaseEnded || !strings.Contains(rep.State.EndWhy, "turned autopilot off") {
		t.Fatalf("after off: %+v, wrap-ups %d", rep.State, g.count(wrapWords))
	}
	n := len(g.texts)
	g.runIdle(r, 2*time.Hour)
	if len(g.texts) != n || len(g.paused) != 0 {
		t.Errorf("after off: typed %q, paused %q", g.texts[n:], g.paused)
	}

	g = newRig(t)
	r = g.runner()
	g.ready = false
	g.start(time.Time{})
	g.tick(r) // the brief can't be typed yet
	st, err = Store{Home: g.home}.Off(g.now)
	if err != nil || st.Phase != PhaseStopping {
		t.Fatalf("off while briefing: %+v %v", st, err)
	}
	g.ready = true
	g.now = g.now.Add(time.Minute)
	rep = g.tick(r)
	if rep.State.Phase != PhaseEnded || len(rep.Events) != 1 || !strings.Contains(rep.Events[0], "before the brief was typed") {
		t.Fatalf("off while briefing, next round: %+v %q", rep.State, rep.Events)
	}
	g.runIdle(r, time.Hour)
	if len(g.texts) != 0 {
		t.Errorf("typed after off: %q", g.texts)
	}
}

// Off while the brief is going in: the brief was typed, so one wrap-up
// follows, and the run writes one stop line only.
func TestOffDuringTheBriefWritesOneStopLine(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.onSend = func() {
		g.onSend = nil
		if _, err := (Store{Home: g.home}).Off(g.now); err != nil {
			t.Error(err)
		}
	}
	g.start(time.Time{})
	var events []string
	for range 5 {
		g.now = g.now.Add(time.Minute)
		events = append(events, g.tick(r).Events...)
	}
	stops := 0
	for _, e := range events {
		if strings.HasPrefix(e, "Autopilot stopped") {
			stops++
		}
	}
	if g.count(briefWords) != 1 || g.count(wrapWords) != 1 || stops != 1 || load(t, g.home).Phase != PhaseEnded {
		t.Errorf("brief %d, wrap-up %d, stop lines %d (%q)", g.count(briefWords), g.count(wrapWords), stops, events)
	}
}

// Here and Close (what the panel and quitting call) never wait for a round,
// not even one that is running the usage refresh.
func TestHereAndCloseDoNotWaitForARound(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.briefed(r, time.Time{})
	g.usage = usage(0.5, g.now.Add(-time.Hour))
	g.refreshDue = true
	started, release := make(chan struct{}), make(chan struct{})
	g.refreshHook = func() { close(started); <-release }
	done := make(chan struct{})
	go func() { g.tick(r); close(done) }()
	<-started
	answered := make(chan bool)
	go func() { here := r.Here(); r.Close(); answered <- here }()
	select {
	case here := <-answered:
		if !here {
			t.Error("Here said another window runs it")
		}
	case <-time.After(2 * time.Second):
		t.Error("Here or Close waited for the round")
	}
	close(release)
	<-done
	if r.Here() {
		t.Error("still holding the lock after Close")
	}
}

// Two Arbor windows on one home: only one runs the autopilot, the nudges are
// the same as with one window, and when that window quits the other takes
// over within the same limits (the count and the last nudge are on disk).
func TestSecondWindowDoesNotDoubleNudge(t *testing.T) {
	one := newRig(t)
	// Two runners on one home, typing through the same fake tmux, so every
	// message is counted once whichever window typed it.
	a, b := one.runner(), one.runner()
	one.briefed(a, time.Time{})
	one.set("idle", "?")
	heres := 0
	for range 60 {
		one.now = one.now.Add(time.Minute)
		ra := a.Tick(context.Background(), one.agents, Config{})
		rb := b.Tick(context.Background(), one.agents, Config{})
		if ra.Here && rb.Here {
			t.Fatal("both windows run the autopilot")
		}
		if ra.Here {
			heres++
		}
	}
	if heres == 0 {
		t.Fatal("the first window never ran it")
	}
	// One window alone over the same hour nudges at most this many.
	want := 1 + int((time.Hour-IdleFor)/NudgeEvery)
	if n := one.count(nudgeWords); n > want || n == 0 {
		t.Fatalf("%d nudges from two windows in an hour, one window makes at most %d", n, want)
	}
	before := one.count(nudgeWords)
	lastNudge := load(t, one.home).LastNudge
	// The first window quits: the second takes over, and waits out NudgeEvery
	// from the last nudge the first one typed.
	a.Close()
	one.now = lastNudge.Add(NudgeEvery - time.Minute)
	if rb := b.Tick(context.Background(), one.agents, Config{}); !rb.Here {
		t.Fatal("the second window did not take over")
	}
	if one.count(nudgeWords) != before {
		t.Fatal("the second window nudged within NudgeEvery of the first window's nudge")
	}
	one.now = lastNudge.Add(NudgeEvery + IdleFor)
	b.Tick(context.Background(), one.agents, Config{})
	b.Tick(context.Background(), one.agents, Config{})
	if one.count(nudgeWords) != before+1 {
		t.Errorf("after the take-over: %d nudges, want %d", one.count(nudgeWords), before+1)
	}
}

// After a restart (a new runner on the same home) the run goes on: the same
// target, the brief not typed again, the count and the spacing kept.
func TestStateReloadsAfterRestart(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.briefed(r, g.now.Add(10*time.Hour))
	g.runIdle(r, IdleFor+NudgeEvery+2*time.Minute)
	saved := load(t, g.home)
	if saved.Nudges != 2 {
		t.Fatalf("nudges before the restart: %d", saved.Nudges)
	}
	r.Close() // Arbor quits

	r2 := g.runner() // Arbor opens again
	g.now = saved.LastNudge.Add(time.Minute)
	rep := g.tick(r2)
	if !rep.Here || !rep.Active || rep.State.Run != saved.Run || rep.State.Target != lead {
		t.Fatalf("after the restart: %+v", rep)
	}
	if g.count(briefWords) != 1 {
		t.Error("the brief was typed again after the restart")
	}
	if g.count(nudgeWords) != 2 {
		t.Error("nudged within NudgeEvery of the nudge before the restart")
	}
	g.runIdle(r2, NudgeEvery+IdleFor)
	if st := load(t, g.home); st.Nudges != 3 {
		t.Errorf("nudges after the restart: %d, want the count to go on at 3", st.Nudges)
	}
	// The file is under the home and private.
	info, err := os.Stat(filepath.Join(g.home, "autopilot.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("autopilot.json: %v %v", info, err)
	}
}

// The done line ends the run (no wrap-up); one from before the brief does
// not count.
func TestDoneMarkerStopsNudging(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.set("idle", "Old night.\nAUTOPILOT DONE")
	g.briefed(r, time.Time{})
	g.now = g.now.Add(IdleFor + time.Minute)
	g.tick(r)
	g.now = g.now.Add(time.Minute)
	g.tick(r)
	if st := load(t, g.home); st.Phase != PhaseOn {
		t.Fatalf("an old done line ended the run: %+v", st)
	}
	g.set("idle", "Summary is in the log.\n**AUTOPILOT DONE**")
	g.now = g.now.Add(time.Minute)
	rep := g.tick(r)
	if rep.State.Phase != PhaseEnded || !strings.Contains(rep.State.EndWhy, "said it is done") {
		t.Fatalf("done: %+v", rep.State)
	}
	n := len(g.texts)
	g.runIdle(r, 2*time.Hour)
	if len(g.texts) != n || g.count(wrapWords) != 0 {
		t.Errorf("typed after done: %q", g.texts[n:])
	}
}

// The target's pane gone (or running another process) ends the run, and
// nothing is typed anywhere.
func TestPaneGoneEndsWithoutTyping(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.briefed(r, time.Time{})
	g.panes[0].PID = 999 // a new process in the same pane id
	g.set("idle", "?")
	g.now = g.now.Add(time.Hour)
	rep := g.tick(r)
	if rep.State.Phase != PhaseEnded || len(g.texts) != 1 {
		t.Errorf("pane changed: %+v, typed %q", rep.State, g.texts)
	}
}

// The brief waits for the input line and is tried again after RetryAfter.
func TestBriefWaitsForTheInputLine(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.ready = false
	g.start(time.Time{})
	g.tick(r)
	g.ready = true
	g.now = g.now.Add(RetryAfter / 2)
	g.tick(r)
	if len(g.texts) != 0 {
		t.Fatal("tried again before RetryAfter")
	}
	g.now = g.now.Add(RetryAfter)
	g.tick(r)
	st := load(t, g.home)
	if g.count(briefWords) != 1 || st.Phase != PhaseOn || st.Briefed.IsZero() {
		t.Fatalf("brief: %+v %q", st, g.texts)
	}
	b := g.texts[0]
	for _, want := range []string{"never merge", "never force-push", "never push to main", "never delete data", st.Log, DoneMarker, "Stay inside the goal"} {
		if !strings.Contains(b, want) {
			t.Errorf("the brief lacks %q: %s", want, b)
		}
	}
	if len(b) > 2000 {
		t.Errorf("the brief is %d bytes", len(b))
	}
}

// A second :autopilot while one runs is refused.
func TestOneRunAtATime(t *testing.T) {
	g := newRig(t)
	g.start(time.Time{})
	if _, err := (Store{Home: g.home}).Start(State{Target: lead}, g.now); !errors.Is(err, ErrActive) {
		t.Errorf("second start: %v", err)
	}
}

func TestParseArgs(t *testing.T) {
	now := time.Date(2026, 11, 24, 23, 30, 0, 0, time.Local)
	cases := []struct {
		in    string
		until time.Time
		goal  string
		bad   bool
	}{
		{"", time.Time{}, "", false},
		{"8am", time.Date(2026, 11, 25, 8, 0, 0, 0, time.Local), "", false},
		{"8:30AM finish the docs", time.Date(2026, 11, 25, 8, 30, 0, 0, time.Local), "finish the docs", false},
		{"23:45 ship it", time.Date(2026, 11, 24, 23, 45, 0, 0, time.Local), "ship it", false},
		{"11pm x", time.Date(2026, 11, 25, 23, 0, 0, 0, time.Local), "x", false},
		{"12am", time.Date(2026, 11, 25, 0, 0, 0, 0, time.Local), "", false},
		{"8 tests are failing", time.Time{}, "8 tests are failing", false},
		{"8 am fix docs", time.Date(2026, 11, 25, 8, 0, 0, 0, time.Local), "fix docs", false},
		{"7:30 PM", time.Date(2026, 11, 25, 19, 30, 0, 0, time.Local), "", false},
		{"fix\tthe\nbuild", time.Time{}, "fix the build", false},
		{"13pm", time.Time{}, "", true},
		{"25:00", time.Time{}, "", true},
	}
	for _, c := range cases {
		until, goal, err := ParseArgs(c.in, now)
		if (err != nil) != c.bad || !until.Equal(c.until) || goal != c.goal {
			t.Errorf("%q: %v %q %v", c.in, until, goal, err)
		}
	}
	if _, goal, _ := ParseArgs(strings.Repeat("a", 900), now); len(goal) != MaxGoal {
		t.Errorf("goal not capped: %d", len(goal))
	}
}

func TestSaidDone(t *testing.T) {
	for text, want := range map[string]bool{
		"AUTOPILOT DONE":                    true,
		"Summary.\n\n**AUTOPILOT DONE.**":   true,
		"I will write AUTOPILOT DONE later": false,
		"":                                  false,
	} {
		if SaidDone(text) != want {
			t.Errorf("%q: %v", text, !want)
		}
	}
}

func TestLogPath(t *testing.T) {
	at := time.Date(2026, 11, 24, 23, 0, 0, 0, time.Local)
	if got := LogPath("/work/proj", at); got != "/work/proj/.arbor-autopilot/2026-11-24-decisions.md" {
		t.Errorf("log path %q", got)
	}
	if LogPath("", at) != "" || LogPath("rel", at) != "" {
		t.Error("a missing or relative folder gave a path")
	}
}

// A background command under the agent holds the brief and the wrap-up for
// at most BusyWait, with a notice and a Waiting line, then they go in anyway
// (Send still wants an idle agent at an empty input line). Nudges wait for it
// however long it runs; live workers hold everything.
func TestBusyAgentWaitsBoundedForBriefAndWrapUp(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.busy = true
	g.set("idle", "")
	g.start(time.Time{})
	var notes []string
	var rep Report
	for range int(BusyWait/time.Minute) - 1 {
		rep = g.tick(r)
		notes = append(notes, rep.Notes...)
		g.now = g.now.Add(time.Minute)
	}
	if len(g.texts) != 0 {
		t.Fatalf("typed into a busy agent before BusyWait: %q", g.texts)
	}
	if !strings.Contains(rep.Waiting, "npm run dev") || len(notes) != 1 || !strings.Contains(notes[0], "npm run dev") {
		t.Errorf("waiting %q, notes %q", rep.Waiting, notes)
	}
	g.now = g.now.Add(time.Minute)
	g.tick(r)
	if g.count(briefWords) != 1 {
		t.Fatalf("no brief after BusyWait: %q", g.texts)
	}
	g.runIdle(r, 2*time.Hour) // still busy: no nudge
	if g.count(nudgeWords) != 0 {
		t.Errorf("nudged a busy agent: %d", g.count(nudgeWords))
	}
	if _, err := (Store{Home: g.home}).Off(g.now); err != nil {
		t.Fatal(err)
	}
	start := g.now
	for g.now.Sub(start) < BusyWait-time.Minute {
		g.now = g.now.Add(time.Minute)
		g.tick(r)
	}
	if g.count(wrapWords) != 0 {
		t.Fatal("wrap-up typed into a busy agent before BusyWait")
	}
	g.now = g.now.Add(2 * time.Minute)
	g.tick(r)
	if g.count(wrapWords) != 1 {
		t.Error("no wrap-up after BusyWait")
	}

	// Live workers hold the brief however long.
	g = newRig(t)
	r = g.runner()
	a := g.agents["%1"]
	a.State, a.LiveWorkers = "idle", 2
	g.agents["%1"] = a
	g.start(time.Time{})
	g.runIdle(r, time.Hour)
	if len(g.texts) != 0 {
		t.Errorf("typed into a lead with live workers: %q", g.texts)
	}
}

// With no fresh weekly figure the autopilot runs the usage refresh
// itself (when the shared claim says it is due) and stops on what it brings.
func TestHardStopRefreshesAStaleFigure(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.briefed(r, time.Time{})
	g.usage = usage(0.5, g.now.Add(-time.Hour)) // stale
	g.refreshTo = 0.95
	g.now = g.now.Add(time.Minute)
	g.tick(r)
	if g.refreshes != 0 || load(t, g.home).Phase != PhaseOn {
		t.Fatal("refreshed although the claim was not due")
	}
	g.refreshDue = true
	g.set("working", "")
	g.now = g.now.Add(time.Minute)
	rep := g.tick(r)
	if g.refreshes != 1 || rep.State.Phase != PhaseStopping || !rep.State.Pause || g.count(wrapWords) != 1 {
		t.Errorf("after the refresh: %d refreshes, %+v", g.refreshes, rep.State)
	}
}

// Another Claude in the target's pane (a new process, or another
// conversation) ends the run; nothing is typed into it.
func TestChangedAgentInThePaneEndsTheRun(t *testing.T) {
	for name, change := range map[string]func(*Agent){
		"another process":      func(a *Agent) { a.PID = 555 },
		"another conversation": func(a *Agent) { a.SessionID = "conv-9" },
	} {
		g := newRig(t)
		r := g.runner()
		g.briefed(r, time.Time{})
		a := g.agents["%1"]
		a.State, a.Last = "idle", "?"
		change(&a)
		g.agents["%1"] = a
		g.now = g.now.Add(time.Hour)
		rep := g.tick(r)
		if rep.State.Phase != PhaseEnded || len(g.texts) != 1 || !strings.Contains(rep.State.EndWhy, "another agent") {
			t.Errorf("%s: %+v, typed %q", name, rep.State, g.texts)
		}
	}
}

// A save that fails after a message was typed: the brief is not typed again,
// and the nudges keep their spacing and cap; nothing more is typed until a
// save works.
func TestFailedSaveNeverResendsOrEscapesTheLimits(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	g := newRig(t)
	r := g.runner()
	g.start(time.Time{})
	g.ready = false
	g.tick(r) // the runner lock is taken (its file made) before the folder turns read-only
	g.ready = true
	g.now = g.now.Add(RetryAfter)
	if err := os.Chmod(g.home, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(g.home, 0o700) })
	rep := g.tick(r) // types the brief, can't save it
	if g.count(briefWords) != 1 || rep.Err == nil {
		t.Fatalf("brief %d, err %v", g.count(briefWords), rep.Err)
	}
	g.runIdle(r, 3*time.Hour)
	if n := len(g.texts); n != 1 {
		t.Fatalf("typed %d messages while no save worked: %q", n, g.texts)
	}
	os.Chmod(g.home, 0o700)
	g.now = g.now.Add(time.Minute)
	g.tick(r)
	st := load(t, g.home)
	if st.Phase != PhaseOn || st.Briefed.IsZero() || g.count(briefWords) != 1 {
		t.Errorf("after the save worked: %+v, briefs %d", st, g.count(briefWords))
	}
}

// The change lock is not held while Arbor types: ":autopilot off" from
// another window in the middle of a nudge goes through at once, and the round
// keeps both the nudge and the off.
func TestOffDuringATypedNudgeIsKept(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.briefed(r, time.Time{})
	var offErr error
	took := time.Duration(0)
	g.onSend = func() {
		g.onSend = nil
		start := time.Now()
		_, offErr = Store{Home: g.home}.Off(g.now)
		took = time.Since(start)
	}
	g.set("idle", "?")
	g.now = g.now.Add(time.Minute)
	g.tick(r)
	g.now = g.now.Add(IdleFor)
	g.tick(r)
	if offErr != nil || took > time.Second {
		t.Fatalf("off during the nudge: %v after %v", offErr, took)
	}
	st := load(t, g.home)
	if st.Phase != PhaseStopping || st.Nudges != 1 || st.LastNudge.IsZero() {
		t.Errorf("after the round: %+v", st)
	}
	g.now = g.now.Add(time.Minute)
	g.tick(r)
	if g.count(wrapWords) != 1 || load(t, g.home).Phase != PhaseEnded {
		t.Errorf("no wrap-up after the off: %q", g.texts)
	}
}

// The brief stays within one paste (tmuxdesk.MaxReplyRunes) with the
// longest goal and a long folder, and the log is kept out of git.
func TestTextsFitAndKeepTheLogOutOfGit(t *testing.T) {
	s := State{Project: strings.Repeat("p", 60), Goal: strings.Repeat("g", MaxGoal), Until: time.Now(),
		Log: LogPath("/"+strings.Repeat("folder/", 30), time.Now()), StopWhy: strings.Repeat("w", 120), Pause: true}
	for name, text := range map[string]string{"brief": Brief(s), "nudge": Nudge(s), "wrap-up": WrapUp(s)} {
		if n := utf8.RuneCountInString(text); n > tmuxdesk.MaxReplyRunes {
			t.Errorf("the %s is %d characters, more than one paste (%d)", name, n, tmuxdesk.MaxReplyRunes)
		}
	}
	if b := Brief(s); !strings.Contains(b, "info/exclude") || !strings.Contains(b, LogDir+"/") {
		t.Errorf("the brief does not keep the log out of git: %s", b)
	}
	if w := WrapUp(s); !strings.Contains(w, "never the decisions log") {
		t.Errorf("the wrap-up may commit the log: %s", w)
	}
}

// A message that keeps failing for the same reason (the box still holds
// text) is said once, not every round; a new reason is said again.
func TestTheSameReasonIsSaidOnce(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.ready = false
	g.start(time.Time{})
	var notes []string
	for range 30 {
		notes = append(notes, g.tick(r).Notes...)
		g.now = g.now.Add(time.Minute)
	}
	if len(notes) != 1 {
		t.Errorf("notes %q, want the reason once", notes)
	}
}

// At the weekly hard stop the wrap-up does not wait for a background
// command: it goes in at the first round the agent can take it, and the
// pause follows.
func TestHardStopWrapUpDoesNotWaitForABackgroundCommand(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.briefed(r, time.Time{})
	g.busy = true
	g.set("idle", "Waiting on the dev server.")
	g.usage = usage(0.95, g.now)
	g.now = g.now.Add(time.Minute)
	g.tick(r)
	if g.count(wrapWords) != 1 {
		t.Fatalf("no wrap-up at the hard stop with a background command: %q", g.texts)
	}
	g.now = g.now.Add(2 * time.Minute)
	g.usage = usage(0.95, g.now)
	g.tick(r)
	if len(g.paused) != 1 {
		t.Errorf("not paused after the wrap-up: %q", g.paused)
	}
}

// The outside check's hook: the run's pull requests are looked at at most
// every PRCheckEvery while it goes, and once, final, when it ends.
func TestOnPRsAskedEveryHalfHourAndOnceAtTheEnd(t *testing.T) {
	g := newRig(t)
	type ask struct {
		cwd   string
		final bool
	}
	var asks []ask
	d := g.deps()
	d.OnPRs = func(s State, final bool) { asks = append(asks, ask{s.Target.Cwd, final}) }
	r := NewRunner(d)
	g.briefed(r, g.now.Add(2*time.Hour))
	if len(asks) != 0 {
		t.Fatalf("asked right after the brief: %v", asks)
	}
	for range 29 {
		g.now = g.now.Add(time.Minute)
		g.tick(r)
	}
	if len(asks) != 0 {
		t.Fatalf("asked before half an hour: %v", asks)
	}
	g.now = g.now.Add(2 * time.Minute)
	g.tick(r)
	if len(asks) != 1 || asks[0] != (ask{"/work/proj", false}) {
		t.Fatalf("no ask after half an hour: %v", asks)
	}
	g.now = g.now.Add(10 * time.Minute)
	g.tick(r)
	if len(asks) != 1 {
		t.Fatalf("a second ask ten minutes later: %v", asks)
	}
	// The stop time comes: the wrap-up is typed, the agent says done, and the
	// run ends with one final ask.
	g.set("idle", "")
	for range 130 {
		g.now = g.now.Add(time.Minute)
		g.tick(r)
		if st := load(t, g.home); st.Phase == PhaseEnded {
			break
		}
	}
	if st := load(t, g.home); st.Phase != PhaseEnded {
		t.Fatalf("the run did not end: %s", st.Phase)
	}
	finals := 0
	for _, a := range asks {
		if a.final {
			finals++
		}
	}
	if finals != 1 || !asks[len(asks)-1].final {
		t.Errorf("asks %v", asks)
	}
}

// A run that ended before its agent was briefed opened no pull request: no ask.
func TestOnPRsNotAskedForARunThatWasNeverBriefed(t *testing.T) {
	g := newRig(t)
	n := 0
	d := g.deps()
	d.OnPRs = func(State, bool) { n++ }
	r := NewRunner(d)
	g.start(g.now.Add(time.Minute))
	g.ready = false // the brief can never be typed
	g.now = g.now.Add(2 * time.Minute)
	g.tick(r)
	if st := load(t, g.home); st.Phase != PhaseEnded || n != 0 {
		t.Errorf("phase %s, asks %d", st.Phase, n)
	}
}

// The brief tells the agent to name each pull request it opens, in the
// decisions log: only those are reviewed.
func TestBriefAsksForPRLines(t *testing.T) {
	b := Brief(State{Log: "/w/.arbor-autopilot/2026-11-26-decisions.md"})
	if !strings.Contains(b, "starts with PR: and the pull request's full address") {
		t.Errorf("the brief does not ask for PR lines: %s", b)
	}
}

// Settings and the autopilot each name the hard stop's default: they agree.
func TestHardStopDefaultMatchesSettings(t *testing.T) {
	if keys.DefaultHardCeiling != DefaultHardCeiling {
		t.Errorf("keys says %d, autopilot says %d", keys.DefaultHardCeiling, DefaultHardCeiling)
	}
}

func TestTheBriefNoteNamesTheAgent(t *testing.T) {
	g := newRig(t)
	r := g.runner()
	g.start(g.now.Add(3 * time.Hour))
	rep := g.tick(r)
	want := "Autopilot on for " + rep.State.Target.Name + ": it has its brief"
	if rep.State.Target.Name == "" || len(rep.Notes) != 1 || rep.Notes[0] != want {
		t.Errorf("notes %q, want [%q]", rep.Notes, want)
	}
}
