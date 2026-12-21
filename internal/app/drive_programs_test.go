package app

import (
	"testing"
)

func TestAnAgentArborStartedOfCodexOrOpenCodeIsADriveTargetWithItsOwnProcess(t *testing.T) {
	type scene struct {
		e    *deskEnv
		name string
		pid  int
	}
	for what, build := range map[string]func(t *testing.T) scene{
		"codex": func(t *testing.T) scene {
			c := newCodexCloseEnv(t)
			return scene{c.deskEnv, c.name, 71000}
		},
		"opencode": func(t *testing.T) scene {
			c := newOCCloseEnv(t)
			return scene{c.deskEnv, c.name, 72000}
		},
	} {
		sc := build(t)
		m := sc.e.m
		selectAgent(t, m, sc.name)
		tg, _, why := m.autopilotTarget()
		if why != "" || tg.Pane != "%1" || tg.PanePID != sc.pid || tg.ClaudePID != 0 || tg.Kind().Name == "" || tg.Kind().IsClaudeCode() {
			t.Errorf("%s: target %+v, why %q", what, tg, why)
		}
		if err := m.ws.SetProjectLead(sc.e.a.ID, sc.name); err != nil {
			t.Fatal(err)
		}
		sc.e.poll(t)
		rows := m.leadRows()
		if len(rows) != 1 || rows[0].Name != sc.name || rows[0].PID != sc.pid {
			t.Errorf("%s: lead rows %+v", what, rows)
		}
		if len(rows) == 1 {
			if lt, why := autopilotUsable(rows[0], m.agents.OwnPane()); why != "" || lt.PanePID != sc.pid {
				t.Errorf("%s: the nudge's target %+v, why %q", what, lt, why)
			}
		}
	}
}
