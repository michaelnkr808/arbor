package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAListedAgentsTargetCarriesItsListedStart(t *testing.T) {
	m, _, _, _ := newState(t)
	d := tmuxdesk.New()
	d.TmuxBin = "/usr/bin/true"
	d.Getenv = func(string) string { return "" }
	m.desk = d
	const start = "Thu Dec 10 17:00:00 2026"
	m.agents.TmuxNames = map[string]string{"s1": "agent1"}
	m.agents.TmuxPanes = map[string]string{"s1": "%5"}
	m.agents.restore.starts = map[string]string{"s1": start}
	row := Row{Key: programs.ClaudeKey("s1"), Session: &claudecode.Session{ID: "s1", PID: 4321}}
	row.Runtime = "claude"
	got, why := m.answerTargetOf(row)
	if why != "" {
		t.Fatalf("refused: %s", why)
	}
	if want := (tmuxdesk.Target{PaneID: "%5", Session: "agent1", PID: 4321, Start: start}); got.Pane != want {
		t.Fatalf("target %+v, want %+v", got.Pane, want)
	}
}
