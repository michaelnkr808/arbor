package app

import (
	"context"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestCloseKeepsAModelNobodyExplainedAndSaysSo(t *testing.T) {
	real := closeStart
	r := newCloseEnv(t)
	closeStart = real
	var started []tmuxdesk.StartOptions
	r.m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		started = append(started, o)
		return tmuxdesk.Started{Name: o.Name, Pane: closeNewPane, PID: closeNewPID, SessionID: o.SessionID}, true, nil
	})
	n := r.m.tree.Get(r.nodes["spec"])
	n.AgentModel, n.ModelFrom, n.ModelRan = "opus", tree.ModelPicked, "claude-sonnet-4-5"
	r.poll(t)
	r.ask(t, "spec")
	r.set(t, "spec", "working")
	r.finish(t, "spec")
	if len(started) != 1 || started[0].Model != "claude-sonnet-4-5" {
		t.Fatalf("started %+v, notice %q", started, r.m.notice)
	}
	if !strings.Contains(r.m.notice, "it starts again as a new conversation, kept on Sonnet, it was switched while it ran") {
		t.Errorf("notice %q", r.m.notice)
	}
	if n.AgentModel != "claude-sonnet-4-5" || n.ModelFrom != tree.ModelPicked || n.ModelRan != "" || n.ModelWas != "" {
		t.Errorf("recorded %+v", n)
	}
}

func TestCloseSaysWhichModelItLeft(t *testing.T) {
	closes := freshCloses(t)
	closes[programs.IDGrok] = func(t *testing.T) cutClose {
		real := closeStartGrok
		c := newGKCloseEnv(t)
		closeStartGrok = real
		return cutClose{c.deskEnv, c.name, func() {
			c.ask(t)
			c.show(t, gkScreen(t, "turn-thinking"))
			c.show(t, gkScreen(t, "turn-wrapup-answer"))
			c.show(t, gkScreen(t, "turn-wrapup-answer"))
		}}
	}
	for id, open := range closes {
		k := programs.ByID(id)
		t.Run(k.Name, func(t *testing.T) {
			standInOnPath(t, k.Program)
			e := open(t)
			n := agentNamed(e.m.tree, e.name)
			n.AgentModel, n.ModelFrom, n.ModelSeen, n.ModelShown = "first-model", tree.ModelPicked, "First Model", "Other Model"
			started := e.m.agents.Inner().Started[e.name]
			started.Model, started.ModelFrom = n.AgentModel, n.ModelFrom
			e.m.agents.Inner().Started[e.name] = started
			e.m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
				return tmuxdesk.Started{Name: o.Name, Pane: "%9", PID: 79009, SessionID: o.SessionID}, true, nil
			})
			e.poll(t)
			e.run()
			if !strings.HasPrefix(e.m.notice, "Closed "+e.name+": it starts again as a new ") || !strings.Contains(e.m.notice, ", was on ") || !strings.Contains(e.m.notice, ", started on first-model") {
				t.Errorf("notice %q", e.m.notice)
			}
		})
	}
}
