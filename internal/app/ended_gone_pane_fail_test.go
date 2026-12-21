package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAFailedRBackOnAnEndedRowWithOnlyThePersonsShellLeavesOneRowThatRetries(t *testing.T) {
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
	t.Setenv("FAKE_TMUX_FAIL", "no server")
	cmd := pressCmd(m, "R")
	for _, msg := range messages(cmd) {
		if _, ok := m.tv.Update(msg); !ok {
			m.Update(msg)
		}
	}
	m.View()
	if !strings.Contains(m.notice, "Not restored solo") {
		t.Fatalf("the start did not fail: %q", m.notice)
	}
	count := 0
	for _, line := range rowNames(m) {
		if strings.HasPrefix(line, "solo |") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("%d rows for solo: %v", count, rowNames(m))
	}
	for _, row := range m.agents.AgentRows() {
		if row.Name == "solo" && (row.State != agentsview.StoppedByRestartWords || agentsview.IsEndedRow(row)) {
			t.Fatalf("the row of solo reads %q, want what a restart stopped", row.State)
		}
	}
}
