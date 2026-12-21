package app

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// A calm tick of the agent poll (agentsview agents_calm.go) is quiet: it is
// handled outside the project's lock and draws nothing. When it decides to
// poll it only hands over a normal tick, so the poll starts the way every poll
// does: under the lock, from a tree that took in what another window saved.
func TestACalmTickThatPollsGoesThroughTheLockedReload(t *testing.T) {
	e := newClaudeEnv(t)
	m := e.m
	send(m, tea.WindowSizeMsg{Width: 140, Height: 30})
	two := secondWindow(t, e.projectEnv, e.a)
	addKept(two.tree, "beta", "tmux:beta")
	if err := tree.Save(two.savePath, two.tree.State()); err != nil {
		t.Fatal(err)
	}
	_, cmd := m.Update(agentsview.PollWaitMsg{})
	if m.agents.Inner().Polling {
		t.Fatal("the calm tick started a poll itself, outside the lock and before the reload")
	}
	var handed []tea.Msg
	for _, msg := range messages(cmd) {
		if _, ok := msg.(agentsview.ClaudeTickMsg); ok {
			handed = append(handed, msg)
		}
	}
	if len(handed) != 1 {
		t.Fatalf("the calm tick handed over %d normal ticks, want 1", len(handed))
	}
	m.Update(handed[0])
	if agentNamed(m.tree, "beta") == nil {
		t.Error("the poll started from a tree that did not take in the other window's save")
	}
	if !m.agents.Inner().Polling {
		t.Error("the handed-over tick started no poll")
	}
}
