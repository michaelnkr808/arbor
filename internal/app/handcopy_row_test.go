package app

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// A claude --resume of an agent's conversation in another terminal (a hand
// copy) lists under the conversation's plain id once it runs alone
// (agentsview.GiveIDs): the same key Arbor's record of the agent holds. Its
// row is that other process, never the agent's record.
func TestAHandCopysRowIsNeverTakenForTheAgentsRecord(t *testing.T) {
	both := []claudecode.Session{{SessionID: "conv", PID: 300}, {SessionID: "conv", PID: 500}}
	agentsview.GiveIDs(both, map[int]bool{300: true}) // Arbor's agent (300) and the hand copy (500) both run
	alone := []claudecode.Session{{SessionID: "conv", PID: 500, State: claudecode.StateIdle}}
	agentsview.GiveIDs(alone, nil) // the agent stopped: the hand copy has the plain id
	if alone[0].ID != both[0].ID {
		t.Fatalf("the hand copy alone has %q, the record %q: the keys must collide for this test", alone[0].ID, both[0].ID)
	}
	key := "claude:" + alone[0].ID

	for _, paused := range []bool{true, false} { // paused by w, or died while running
		s := newFoldScene(t, false, false, true)
		rec, err := s.m.tree.AddAgentNode(tree.RootID, "fa", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		rec.ClaudeID, rec.AgentRuntime, rec.Paused, rec.ResumeID = both[0].ID, tree.RuntimeClaude, paused, "conv"
		tracking.WriteProcess(rec, tracking.Written{Pane: tracking.Pane{Server: "srv1", Session: "fa", ID: "%3", First: tracking.Proc{PID: 300, Start: "S300"}}, At: time.Now()})
		in := s.m.agents.Inner()
		in.Sessions = append(in.Sessions, alone[0])
		in.TmuxNames = map[string]string{alone[0].ID: "plain"} // the hand copy runs in a tmux session of its own
		in.TmuxPanes = map[string]string{alone[0].ID: "%20"}
		s.m.agents.SetPollFacts(map[string]string{alone[0].ID: "S500"}, "srv1")
		s.m.trackStale() // as the poll that read these would

		if got := s.m.oneNodeFor(key); got == rec.ID {
			t.Errorf("paused %v: the hand copy's row finds the agent's record", paused)
		}
		if got := s.m.claudeNodeIn(s.m.project.ID, alone[0].ID); got != nil && got.ID == rec.ID {
			t.Errorf("paused %v: the hand copy's session finds the agent's record", paused)
		}
		hand, err := s.m.tree.AddAgentNode(tree.RootID, "fa", tree.NodeAgent, key)
		if err != nil {
			t.Fatal(err)
		}
		hand.ClaudeID, hand.AgentRuntime, hand.Outside, hand.Process.ClaudePID, hand.Process.ClaudeStart = alone[0].ID, tree.RuntimeClaude, true, 500, "S500"
		s.m.trackStale()
		if got := s.m.oneNodeFor(key); got != hand.ID {
			t.Errorf("paused %v: the hand copy's row finds %q, want its own node %q", paused, got, hand.ID)
		}
		// The agent's own session (in its tmux session) still finds its record.
		in.TmuxNames[alone[0].ID], in.TmuxPanes[alone[0].ID] = "fa", "%3"
		in.Sessions[len(in.Sessions)-1].PID = 300
		s.m.agents.SetPollFacts(map[string]string{alone[0].ID: "S300"}, "srv1")
		rec.Paused = false
		s.m.trackStale()
		if got := s.m.claudeNodeIn(s.m.project.ID, alone[0].ID); got == nil || got.ID != rec.ID {
			t.Errorf("paused %v: the agent's own session no longer finds its record: %v", paused, got)
		}
	}
}
