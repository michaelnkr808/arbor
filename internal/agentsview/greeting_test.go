package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/notify"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const greetingText = "Read your brief and carry on."

func (r *lifeRig) canStart() {
	r.t.Helper()
	bin := r.t.TempDir()
	for _, name := range []string{r.k.Program, r.k.Process()} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			r.t.Fatal(err)
		}
	}
	r.t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	d := tmuxdesk.New()
	d.TmuxBin = "/usr/bin/true"
	r.s.EnableDesk(d)
	r.s.SetOutsideOps("", claudecode.PSStart, nil)
	r.s.agents.Ctx, r.s.agents.Started = context.Background(), map[string]StartedAgent{}
	r.s.SetRestoreStart(func(ctx context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		return tmuxdesk.Started{Name: o.Name, Pane: "%1", PID: r.pid + 1}, false, tmuxdesk.MarkIn(ctx).Take(o.Name, tmuxdesk.Report{})
	})
}

func (r *lifeRig) window(opened time.Time) *lifeRig {
	s := &State{}
	s.Start(r.h)
	s.agents.Now = func() time.Time { return r.at }
	s.notify = notifyState{Notifier: &notify.Notifier{}, Now: time.Now, StartedAt: opened, Cfg: workspace.DefaultNotifyConfig()}
	s.agents.Projects = r.s.agents.Projects
	w := *r
	w.s = s
	return &w
}

func (r *lifeRig) with(w *lifeRig, states ...CodexState) {
	r.t.Helper()
	for _, state := range states {
		w.at, w.created, w.pid, w.server = r.at, r.created, r.pid, r.server
		r.poll(state)
		w.poll(state)
	}
}

func (r *lifeRig) closesFresh(greeting string) {
	r.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var err error
	if r.k.IsCodex() {
		time.AfterFunc(300*time.Millisecond, cancel)
		_, err = r.s.StartCodexFresh(ctx, r.h.project.Path, "keen", false, "", greeting)
	} else {
		_, err = r.s.StartScreenFresh(ctx, r.k, r.h.project.Path, "keen", false, greeting)
	}
	if err != nil {
		r.t.Fatal(err)
	}
}

func eachGreeted(t *testing.T, run func(t *testing.T, r *lifeRig)) {
	t.Helper()
	eachLife(t, func(t *testing.T, r *lifeRig) {
		if !r.k.FirstPromptIsTurn() {
			t.Skip("its first prompt is no turn")
		}
		r.canStart()
		run(t, r)
	})
}

var greetedTurns = []CodexState{CodexStarting, CodexStarting, CodexIdle, CodexWorking, CodexWorking, CodexIdle, CodexIdle, CodexIdle}

func TestTheFirstMessageOfAClosesNewStartSaysNothingInAnyWindow(t *testing.T) {
	eachGreeted(t, func(t *testing.T, r *lifeRig) {
		w := r.window(time.Now().Add(-time.Hour))
		r.with(w, CodexIdle, CodexIdle)
		r.stops(workspace.StopForClose)
		r.gone(1)
		r.closesFresh(greetingText)
		r.startsAgain()
		r.with(w, greetedTurns...)
		if a, b := r.said(), w.said(); a != "" || b != "" {
			t.Errorf("Arbor's first message said %q, and %q in the other window", a, b)
		}
		r.with(w, CodexWorking, CodexWorking, CodexIdle, CodexIdle, CodexIdle)
		if a, b := r.said(), w.said(); a != "keen finished" || b != a {
			t.Errorf("its own turn said %q, and %q in the other window", a, b)
		}
	})
}

func TestACloseThatGivesNoFirstMessageKeepsTheFirstTurnsWord(t *testing.T) {
	eachGreeted(t, func(t *testing.T, r *lifeRig) {
		w := r.window(time.Now().Add(-time.Hour))
		r.with(w, CodexIdle, CodexIdle)
		r.stops(workspace.StopForClose)
		r.gone(1)
		r.closesFresh("")
		r.startsAgain()
		r.with(w, greetedTurns...)
		if a, b := r.said(), w.said(); a != "keen finished" || b != a {
			t.Errorf("its own first turn said %q, and %q in the other window", a, b)
		}
	})
}

func TestAWindowOpenedLongAfterAFirstMessageHearsTheAgentsOwnTurn(t *testing.T) {
	eachGreeted(t, func(t *testing.T, r *lifeRig) {
		r.poll(CodexIdle)
		r.stops(workspace.StopForClose)
		r.gone(1)
		r.closesFresh(greetingText)
		r.startsAgain()
		r.poll(greetedTurns...)
		w := r.window(time.Now().Add(2 * greetWait))
		w.s.notify.Now = func() time.Time { return time.Now().Add(3 * greetWait) }
		w.poll(CodexWorking, CodexWorking, CodexIdle, CodexIdle, CodexIdle)
		if got := w.said(); got != "keen finished" {
			t.Errorf("said %q", got)
		}
	})
}

func TestACutOffStartsFirstMessageSaysNothingEither(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		if !r.k.FirstPromptIsTurn() || r.k.FirstPrompt == programs.PromptTyped {
			t.Skip("its first message is no launch argument")
		}
		n := r.stopped(t, "keen")
		if _, err := r.s.StartScreenFresh(context.Background(), r.k, r.alpha.Path, "keen", false, greetingText); err != nil {
			t.Fatal(err)
		}
		r.reopen(t)
		r.heal(t)
		if at := r.s.greetings()["keen"]; n.Paused || n.Process.TmuxPID <= 1 || time.Since(at) > time.Minute {
			t.Errorf("paused %v, pid %d, greeted at %v", n.Paused, n.Process.TmuxPID, at)
		}
	})
}

func TestAnOnlyAgentsDeadServerIsNoFinishWhenOtherSessionsWereThere(t *testing.T) {
	eachLife(t, func(t *testing.T, r *lifeRig) {
		if !r.rings() {
			t.Skip("its end is not announced")
		}
		r.poll(CodexIdle, CodexWorking, CodexWorking)
		r.server = "200:2"
		r.gone(4)
		if got := r.said(); got != "" {
			t.Errorf("its server's end said %q", got)
		}
	})
}

func TestTheTableSaysWhoseFirstPromptIsATurn(t *testing.T) {
	want := map[string]bool{programs.IDCodex: true, programs.IDAntigravity: true, programs.IDMuse: true}
	for _, k := range programs.All() {
		if k.FirstPromptIsTurn() != want[k.ID] {
			t.Errorf("%s: %v", k.Name, k.FirstPromptIsTurn())
		}
	}
}
