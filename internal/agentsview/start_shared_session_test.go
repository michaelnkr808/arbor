package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAnotherAgentInAPausedAgentsTmuxSessionKeepsItsRowWhileThatAgentStarts(t *testing.T) {
	s, h, _, _ := newState(t)
	n, err := h.tree.AddAgentNode(tree.RootID, "mine", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Paused, n.ResumeID, n.Process.TmuxSession = true, "conv-mine", "owners-shell"
	s.agents.Sessions = []claudecode.Session{
		{ID: "other01", SessionID: "conv-other", PID: 700, State: claudecode.StateIdle},
		{ID: "mine01", SessionID: "conv-mine", PID: 701, State: claudecode.StateIdle},
	}
	s.agents.TmuxNames = map[string]string{"other01": "owners-shell", "mine01": "owners-shell"}
	lock, err := s.host.Workspace().LockRestore("conv-mine")
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	keys := map[string]bool{}
	starting := false
	for _, r := range s.agentRowsWith(false) {
		keys[r.Key] = true
		if r.NodeID == n.ID && r.State == "starting" {
			starting = true
		}
	}
	if !keys["claude:other01"] {
		t.Errorf("the other agent in the same tmux session lost its row while mine starts: %v", keys)
	}
	if keys["claude:mine01"] || !starting {
		t.Errorf("mine's new process should stand behind its starting row: rows %v, starting %v", keys, starting)
	}
}
