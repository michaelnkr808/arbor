package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func endedSolo(t *testing.T, gone bool) (*closeEnv, string) {
	t.Helper()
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
	m.agents.Inner().Started["solo"] = agentsview.StartedAgent{At: time.Now().Add(-time.Hour), ProjectID: r.a.ID, Pane: pane, PID: pid, Program: tmuxdesk.ProgramClaude, Ended: true, PaneDead: !gone, PaneGone: gone}
	selectAgent(t, m, "solo")
	if row, ok := m.agents.CursorRow(); !ok || !agentsview.IsEndedRow(row) {
		t.Fatalf("the row under the cursor: %+v", row)
	}
	return r, r.nodes["solo"]
}

func answer(m *Model, key string) {
	for _, msg := range messages(pressCmd(m, key)) {
		if _, ok := m.tv.Update(msg); !ok {
			m.Update(msg)
		}
	}
	m.View()
}

func tmuxAsked(t *testing.T, words ...string) []string {
	t.Helper()
	log, err := os.ReadFile(os.Getenv("FAKE_TMUX_LOG"))
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(log), "\n") {
		for _, w := range words {
			if strings.Contains(line, w) {
				out = append(out, line)
			}
		}
	}
	return out
}

func soloRows(m *Model) []string {
	var out []string
	for _, line := range rowNames(m) {
		if strings.HasPrefix(line, "solo |") {
			out = append(out, line)
		}
	}
	return out
}

func TestWOnAnEndedRowWithOnlyThePersonsShellStartsItAgainAsRDoes(t *testing.T) {
	r, _ := endedSolo(t, true)
	m := r.m
	m.notice = ""
	press(m, "w")
	if m.notice != "Restoring 1 agent..." {
		t.Fatalf("w says %q", m.notice)
	}
	if bad := tmuxAsked(t, "kill-pane", "kill-session", "send-keys", "paste-buffer", "if-shell"); len(bad) > 0 {
		t.Fatalf("w touched tmux: %q", bad)
	}
}

func TestWOnAnEndedRowWithItsPaneOpenClosesThePaneAsRDoes(t *testing.T) {
	r, _ := endedSolo(t, false)
	m := r.m
	m.notice = ""
	press(m, "w")
	if m.notice != "Closing solo's ended pane..." {
		t.Fatalf("w says %q", m.notice)
	}
}

func TestDOnAnEndedRowWithOnlyThePersonsShellForgetsItAndLeavesTheShell(t *testing.T) {
	r, id := endedSolo(t, true)
	m := r.m
	pressCmd(m, "d")
	if q := m.tv.StopPrompt(); !strings.HasPrefix(q, "Delete solo? y/n") {
		t.Fatalf("d asks %q (notice %q)", q, m.notice)
	}
	answer(m, "y")
	if !strings.HasPrefix(m.notice, "Deleted solo.") {
		t.Fatalf("y says %q", m.notice)
	}
	if n := m.tree.Get(id); n == nil || !n.EndedByYou {
		t.Fatalf("the record of solo was not forgotten: %+v", n)
	}
	r.poll(t)
	if rows := soloRows(m); len(rows) != 0 {
		t.Fatalf("rows for solo after d: %v", rows)
	}
	if bad := tmuxAsked(t, "kill-pane", "kill-session", "send-keys", "paste-buffer", "if-shell"); len(bad) > 0 {
		t.Fatalf("d touched tmux: %q", bad)
	}
}

func TestDOnAnEndedRowWithItsPaneOpenAsksAndNoAnswerKeepsIt(t *testing.T) {
	r, id := endedSolo(t, false)
	m := r.m
	pressCmd(m, "d")
	if q := m.tv.StopPrompt(); !strings.HasPrefix(q, "Delete solo? y/n") {
		t.Fatalf("d asks %q (notice %q)", q, m.notice)
	}
	answer(m, "n")
	if m.notice != "Not deleted" {
		t.Fatalf("n says %q", m.notice)
	}
	if n := m.tree.Get(id); n == nil || n.EndedByYou {
		t.Fatalf("n forgot solo: %+v", n)
	}
	if rows := soloRows(m); len(rows) != 1 {
		t.Fatalf("rows for solo after n: %v", rows)
	}
	if bad := tmuxAsked(t, "kill-pane", "if-shell"); len(bad) > 0 {
		t.Fatalf("n touched tmux: %q", bad)
	}
}

func TestDOnAnEndedRowWithItsPaneOpenForgetsItOnYWhenThePaneIsAlreadyGone(t *testing.T) {
	r, id := endedSolo(t, false)
	m := r.m
	pressCmd(m, "d")
	answer(m, "y")
	if m.notice != "Deleted solo. Its pane had already closed." {
		t.Fatalf("y says %q", m.notice)
	}
	if n := m.tree.Get(id); n == nil || !n.EndedByYou {
		t.Fatalf("the record of solo was not forgotten: %+v", n)
	}
	r.poll(t)
	if rows := soloRows(m); len(rows) != 0 {
		t.Fatalf("rows for solo after d: %v", rows)
	}
}
