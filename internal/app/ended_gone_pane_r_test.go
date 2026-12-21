package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestROnAnEndedRowWithOnlyThePersonsShellLeftStartsItWithoutClosingAnything(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	var pane string
	var pid int
	for _, x := range m.agents.RestartRows() {
		if x.Name == "solo" {
			pane, pid = x.Pane, x.PID
		}
	}
	r.list(map[string]string{"solo": "gone"})
	r.poll(t)
	m.agents.Inner().Started["solo"] = agentsview.StartedAgent{At: time.Now().Add(-time.Hour), ProjectID: r.a.ID, Pane: pane, PID: pid, Program: tmuxdesk.ProgramClaude, Ended: true, PaneGone: true}
	selectAgent(t, m, "solo")
	row, ok := m.agents.CursorRow()
	if !ok || row.State != agentsview.EndedState {
		t.Fatalf("the row under the cursor: %+v", row)
	}
	m.notice = ""
	press(m, "R")
	if m.notice != "Restoring 1 agent..." {
		t.Fatalf("R says %q", m.notice)
	}
	if log, err := os.ReadFile(os.Getenv("FAKE_TMUX_LOG")); err == nil {
		for _, line := range strings.Split(string(log), "\n") {
			for _, bad := range []string{"kill-pane", "kill-session", "send-keys", "paste-buffer", "if-shell"} {
				if strings.Contains(line, bad) {
					t.Errorf("R touched tmux: %q", line)
				}
			}
		}
	}
}
