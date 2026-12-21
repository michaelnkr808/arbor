package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/codexcli"
)

func TestARealStartedCodexOrOpenCodeTargetIsStoppedByItsOwnLimitInARound(t *testing.T) {
	for what, build := range map[string]func(t *testing.T) (*deskEnv, string){
		"codex":    func(t *testing.T) (*deskEnv, string) { c := newCodexCloseEnv(t); return c.deskEnv, c.name },
		"opencode": func(t *testing.T) (*deskEnv, string) { c := newOCCloseEnv(t); return c.deskEnv, c.name },
	} {
		e, name := build(t)
		m := e.m
		selectAgent(t, m, name)
		tg, project, why := m.autopilotTarget()
		if why != "" {
			t.Fatalf("%s: %s", what, why)
		}
		now := time.Date(2026, 12, 18, 23, 0, 0, 0, time.Local)
		var sent []string
		spend := map[string]float64{"ses_a": 1}
		var spendDirs []string
		r := autopilot.NewRunner(autopilot.Deps{
			Store: m.autopilotStore(),
			Now:   func() time.Time { return now },
			Panes: func(context.Context) ([]autopilot.Pane, error) {
				return []autopilot.Pane{{Session: tg.Session, ID: tg.Pane, PID: tg.PanePID}}, nil
			},
			Send:       func(_ context.Context, _ autopilot.Target, text string) error { sent = append(sent, text); return nil },
			Pause:      func(context.Context, string, string, int) error { return nil },
			PauseAgent: func(context.Context, autopilot.Target) error { return nil },
			CodexLimits: func(context.Context) (codexcli.Limits, error) {
				return codexcli.Limits{Secondary: &codexcli.Window{UsedPercent: 95, Minutes: 7 * 24 * 60}}, nil
			},
			OpenCodeSpend: func(_ context.Context, dir string) (map[string]float64, error) {
				spendDirs = append(spendDirs, dir)
				return spend, nil
			},
		})
		st := autopilot.State{Target: tg, ProjectID: tg.ProjectID, Project: project, Goal: "the docs", Until: now.Add(8 * time.Hour), Log: autopilot.LogPath(tg.Cwd, now)}
		if _, err := m.autopilotStore().Start(st, now); err != nil {
			t.Fatal(err)
		}
		m.autopilot.last.Active = true
		cfg := autopilot.Config{HardCeiling: 90, SpendCap: 2}
		rep := r.Tick(context.Background(), m.autopilotAgents(), cfg)
		if what == "opencode" {
			if rep.State.Ended.IsZero() && rep.State.StopWhy == "" && len(sent) == 0 {
				t.Fatalf("opencode: the first round did nothing: %+v", rep)
			}
			now = now.Add(time.Minute)
			spend = map[string]float64{"ses_a": 4}
			rep = r.Tick(context.Background(), m.autopilotAgents(), cfg)
			if len(spendDirs) == 0 || spendDirs[0] != tg.Cwd {
				t.Errorf("opencode: spend read for %q, want %q", spendDirs, tg.Cwd)
			}
		}
		text := rep.State.StopWhy + " " + rep.State.EndWhy
		want := map[string]string{"codex": "Codex's weekly usage is 95%", "opencode": "OpenCode spent $3.00"}[what]
		if !strings.Contains(text, want) {
			t.Errorf("%s: stop %q, want %q; report %+v; sent %q", what, text, want, rep, sent)
		}
	}
}

func TestARunOnACodexOrOpenCodeAgentEndsWhenItsConversationChanges(t *testing.T) {
	for what, build := range map[string]func(t *testing.T) (*deskEnv, string){
		"codex":    func(t *testing.T) (*deskEnv, string) { c := newCodexCloseEnv(t); return c.deskEnv, c.name },
		"opencode": func(t *testing.T) (*deskEnv, string) { c := newOCCloseEnv(t); return c.deskEnv, c.name },
	} {
		e, name := build(t)
		m := e.m
		selectAgent(t, m, name)
		tg, project, why := m.autopilotTarget()
		if why != "" || tg.SessionID == "" {
			t.Fatalf("%s: target %+v, why %q", what, tg, why)
		}
		now := time.Date(2026, 12, 18, 23, 0, 0, 0, time.Local)
		var sent []string
		r := autopilot.NewRunner(autopilot.Deps{
			Store: m.autopilotStore(),
			Now:   func() time.Time { return now },
			Panes: func(context.Context) ([]autopilot.Pane, error) {
				return []autopilot.Pane{{Session: tg.Session, ID: tg.Pane, PID: tg.PanePID}}, nil
			},
			Send: func(_ context.Context, _ autopilot.Target, text string) error { sent = append(sent, text); return nil },
			CodexLimits: func(context.Context) (codexcli.Limits, error) {
				return codexcli.Limits{Secondary: &codexcli.Window{UsedPercent: 5, Minutes: 7 * 24 * 60}}, nil
			},
			OpenCodeSpend: func(context.Context, string) (map[string]float64, error) { return map[string]float64{}, nil },
		})
		st := autopilot.State{Target: tg, ProjectID: tg.ProjectID, Project: project, Goal: "the docs", Until: now.Add(8 * time.Hour), Log: autopilot.LogPath(tg.Cwd, now)}
		if _, err := m.autopilotStore().Start(st, now); err != nil {
			t.Fatal(err)
		}
		m.autopilot.last.Active = true
		agents := m.autopilotAgents()
		if ag := agents[tg.Pane]; ag.SessionID != tg.SessionID {
			t.Fatalf("%s: the round sees conversation %q, the run %q", what, ag.SessionID, tg.SessionID)
		}
		ag := agents[tg.Pane]
		ag.SessionID = "another"
		agents[tg.Pane] = ag
		rep := r.Tick(context.Background(), agents, autopilot.Config{HardCeiling: 90, SpendCap: 2})
		if rep.State.Ended.IsZero() || len(sent) != 0 {
			t.Errorf("%s: the run went on in another conversation: %+v, sent %q", what, rep.State, sent)
		}
	}
}
