package tree

import "testing"

// Pins for the programs-table step (the runtime word an agent record carries): at
// load, an agent saved with no word is Claude Code ("claude"); a word Arbor
// doesn't know is kept as it was, and like every live agent its status is
// put back to idle (nothing runs until a poll says so). These pass on main
// and are not edited by the change.
func TestPinRuntimeWordAtLoad(t *testing.T) {
	m := NewManager("root")
	add := func(name, word string, status NodeStatus) string {
		n, err := m.AddAgentNode(m.State().RootID, name, NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.Kept, n.AgentRuntime, n.Status, n.ClaudeState = name+"-id", true, word, status, "working"
		return n.ID
	}
	empty := add("empty", "", StatusRunning)
	codex := add("codex", RuntimeCodex, StatusRunning)
	other := add("other", "zzz", StatusRunning)
	ended := add("ended", "zzz", StatusKilled)
	state := saveAndLoad(t, m)
	for id, want := range map[string]struct {
		word   string
		status NodeStatus
	}{empty: {RuntimeClaude, StatusIdle}, codex: {RuntimeCodex, StatusIdle}, other: {"zzz", StatusIdle}, ended: {"zzz", StatusKilled}} {
		n := state.Nodes[id]
		if n.AgentRuntime != want.word || n.Status != want.status || n.ClaudeState != "" {
			t.Errorf("%s: word %q status %v state %q; want %q %v", n.Title, n.AgentRuntime, n.Status, n.ClaudeState, want.word, want.status)
		}
	}
}
