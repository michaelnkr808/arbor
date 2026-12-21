package tracking

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAStartingRowOfACodexAgentStartedAgainFindsItsRecord(t *testing.T) {
	n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, AgentRuntime: tree.RuntimeCodex, ClaudeID: "que", LiveKey: "codex:que", ResumeID: "t-1"}
	n.Process.TmuxSession = "que"
	nodes := map[string]*tree.Node{"1.1": n}
	if got := StartingRecord(nodes, "tmux:que"); got != n {
		t.Errorf("w on the starting row of que, resumed and not listed yet, finds %v (Arbor has no record of that agent)", got)
	}
	if got := StartingRecord(nodes, "tmux:other"); got != nil {
		t.Errorf("another name finds %v", got)
	}
	n.Paused = true
	if got := StartingRecord(nodes, "tmux:que"); got != nil {
		t.Errorf("a paused record is taken: %v", got)
	}
	n.Paused = false
	c := &tree.Node{ID: "1.2", Type: tree.NodeAgent, AgentRuntime: tree.RuntimeClaude, ClaudeID: "list-1", LiveKey: "claude:que"}
	if got := StartingRecord(map[string]*tree.Node{"1.2": c}, "tmux:que"); got != nil {
		t.Errorf("a Claude record listed under its own id is taken by a tmux name: %v", got)
	}
}
