package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *closeEnv) startsWith(answer func(ctx context.Context) error) {
	closeStart = func(*Model) func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
		return func(ctx context.Context, _, _ string, _ bool, _ string) (tmuxdesk.Started, error) {
			return tmuxdesk.Started{}, answer(ctx)
		}
	}
}

func TestACloseWhoseStartTmuxAnswersLateNeverSaysItDidNotStart(t *testing.T) {
	late := errors.New("tmux did not answer in time")
	for name, c := range map[string]struct {
		err    error
		notice string
	}{
		"it runs":        {tmuxdesk.LateStart(late, "solo"), "Closed solo: its new conversation runs in tmux session solo"},
		"can't tell":     {tmuxdesk.LateStart(late, ""), "Arbor can't tell whether it started"},
		"runs elsewhere": {tmuxdesk.AlreadyRuns("solo-2", "Arbor started it there"), "it is running already, in tmux session solo-2"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCloseEnv(t)
			r.startsWith(func(context.Context) error { return c.err })
			r.ask(t, "solo")
			r.set(t, "solo", "working")
			r.finish(t, "solo")
			if !strings.Contains(r.m.notice, c.notice) || strings.Contains(r.m.notice, "did not start") || strings.Contains(r.m.notice, "w brings its old conversation back") {
				t.Errorf("notice %q", r.m.notice)
			}
			if n := r.m.tree.Get(r.nodes["solo"]); !n.StoppedByRestart || n.Paused {
				t.Errorf("node %+v", n)
			}
			if r.m.closing.phase != closeNone {
				t.Errorf("phase %v", r.m.closing.phase)
			}
		})
	}
}

func TestEveryProgramsCloseTellsALateStartApart(t *testing.T) {
	for name, set := range map[string]func(r *closeRitual){
		"Claude Code": func(*closeRitual) {},
		"Codex":       func(r *closeRitual) { r.codex = true },
		"OpenCode":    func(r *closeRitual) { r.oc = true },
		"Grok Build":  func(r *closeRitual) { r.gk = true },
		"Antigravity": func(r *closeRitual) { r.agy = true },
		"Muse Code":   func(r *closeRitual) { r.muse = true },
	} {
		t.Run(name, func(t *testing.T) {
			r := newCloseEnv(t)
			r.ask(t, "solo")
			set(&r.m.closing.ritual)
			r.m.closing.phase = closeStarting
			r.m.closeStarted(&r.m.closing, closeStartedMsg{err: tmuxdesk.LateStart(errors.New("tmux did not answer in time"), "solo")})
			if !strings.Contains(r.m.notice, "its new conversation runs in tmux session solo") || strings.Contains(r.m.notice, "did not start") {
				t.Errorf("notice %q", r.m.notice)
			}
		})
	}
}

func TestACloseStopsNothingWhenItsNewStartCantBeNoted(t *testing.T) {
	r := newCloseEnv(t)
	r.realStop = true
	r.ask(t, "spec")
	r.breakStartJournal(t)
	r.set(t, "spec", "working")
	r.finish(t, "spec")
	if !strings.HasPrefix(r.m.notice, "Not closed: spec") || !strings.Contains(r.m.notice, workspace.StartJournalFile+" can't be written") || !strings.Contains(r.m.notice, "nothing was stopped") {
		t.Errorf("notice %q", r.m.notice)
	}
	if n := r.m.tree.Get(r.nodes["spec"]); n.StoppedByRestart || n.Paused || len(r.starts) != 0 || r.m.closing.phase != closeNone {
		t.Errorf("node %+v, starts %v, phase %v", n, r.starts, r.m.closing.phase)
	}
}

func (r *closeEnv) breakStartJournal(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(r.m.ws.Home(), workspace.StartJournalFile), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestEveryProgramsCloseTypesNothingWhenItsNewStartCantBeNoted(t *testing.T) {
	for name, set := range map[string]func(r *closeRitual){
		"Claude Code": func(*closeRitual) {},
		"Codex":       func(r *closeRitual) { r.codex = true },
		"OpenCode":    func(r *closeRitual) { r.oc = true },
		"Grok Build":  func(r *closeRitual) { r.gk = true },
		"Antigravity": func(r *closeRitual) { r.agy = true },
		"Muse Code":   func(r *closeRitual) { r.muse = true },
	} {
		t.Run(name, func(t *testing.T) {
			r := newCloseEnv(t)
			selectAgent(t, r.m, "spec")
			colon(r.m, "close")
			if r.m.closing.phase != closeConfirm {
				t.Fatalf("no question: %q", r.m.notice)
			}
			set(&r.m.closing.ritual)
			r.breakStartJournal(t)
			closeStep(r.m, pressCmd(r.m, "y"))
			if sent := r.send.all(); len(sent) != 0 {
				t.Errorf("typed %v", sent)
			}
			if !strings.HasPrefix(r.m.notice, "Not closed: spec: "+workspace.StartJournalFile+" can't be written (") || !strings.HasSuffix(r.m.notice, "so nothing was typed") {
				t.Errorf("notice %q", r.m.notice)
			}
			if n := r.m.tree.Get(r.nodes["spec"]); n.StoppedByRestart || n.Paused || r.stops != 0 || r.m.closing.phase != closeNone {
				t.Errorf("node %+v, %d stops, phase %v", n, r.stops, r.m.closing.phase)
			}
		})
	}
}

func TestACutLeadsCloseLeavesItsOwedGreetingToTheStart(t *testing.T) {
	real := closeStart
	r := newCloseEnv(t)
	closeStart = real
	r.m.agents.SetBranchOps(nil, func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		return tmuxdesk.Started{Name: o.Name, Pane: closeNewPane, PID: closeNewPID, SessionID: o.SessionID}, tmuxdesk.MarkIn(ctx).Take(o.Name, tmuxdesk.Report{})
	})
	r.toGreeting(t)
	r.cutByQuit(t)
	notes, err := r.m.ws.StartNotes()
	if err != nil || len(notes) != 1 {
		t.Fatalf("notes %+v, err %v", notes, err)
	}
	for _, n := range notes {
		if n.First == nil || !strings.Contains(n.First.Text, "brief") {
			t.Errorf("the greeting is not kept: %+v", n)
		}
	}
	entries, err := r.m.ws.CloseJournal()
	for _, e := range entries {
		if e.Lead {
			t.Errorf("the close would tell of the greeting too: %+v", e)
		}
	}
	if err != nil || len(entries) != 1 {
		t.Errorf("entries %+v, err %v", entries, err)
	}
}
