package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// When the tmux server dies while Arbor keeps running, every agent leaves the
// list at once. The Tree marks the ones it can bring back "stopped by restart"
// (agentops restore.go); the history must not call those "vanished" in Recent.

// vanishedRig is a state in which the agent "worker" (session s1) has just
// left the list: its end is pending, and the poll count is at the point where
// the end would be believed.
func vanishedRig(t *testing.T) (*State, *fakeHost, *tree.Node) {
	t.Helper()
	s, h, _, _ := newState(t)
	s.history.Known = map[string]agentFacts{"worker": {Name: "worker", ProjectName: "alpha", Background: true, SessionID: "s1"}}
	n, err := h.tree.AddAgentNode(tree.RootID, "worker", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Process.TmuxSession, n.Process.TmuxPID, n.ResumeID = "s1", "worker", 100, "conv"
	h.nodes = map[string]*tree.Node{"s1": n}
	s.agents.Polls = 10
	s.HistoryListener([]common.AgentEvent{{Kind: common.EventEnded, Name: "worker", Tmux: "worker"}})
	if _, waiting := s.history.Ends["worker"]; !waiting {
		t.Fatal("the end should wait to be believed")
	}
	return s, h, n
}

// believeEnds moves the poll count to where a pending end is believed and
// settles it, as the end of an Update does.
func believeEnds(s *State) {
	s.agents.Polls += MissesToRemove
	s.settleEnds()
}

func TestNoVanishedRecordForAnAgentStoppedByARestart(t *testing.T) {
	s, _, n := vanishedRig(t)
	n.StoppedByRestart = true // the Tree decided: its process is gone, R restores it
	believeEnds(s)
	if len(s.history.Pending) != 0 {
		t.Errorf("an agent stopped by a restart got %d record(s)", len(s.history.Pending))
	}
	if len(s.history.Ends) != 0 {
		t.Error("the pending end was not dropped")
	}
	if s.history.Recorded["worker"] {
		t.Error("the life was marked as recorded, so a later real end would be skipped")
	}
}

// Without that mark, an agent that left the list is still written as vanished.
func TestAnAgentThatReallyVanishedStillGetsItsRecord(t *testing.T) {
	s, h, _ := vanishedRig(t)
	delete(h.nodes, "s1") // the Tree dropped its node: it ended while Arbor watched
	believeEnds(s)
	if len(s.history.Pending) != 1 {
		t.Errorf("a vanished agent got %d record(s), want 1", len(s.history.Pending))
	}
	if !s.history.Recorded["worker"] {
		t.Error("the record was not noted")
	}
}

// While the Tree has not decided (ps gave no clean answer, so the node is
// neither marked nor dropped) the history waits too, and then follows it.
func TestHistoryWaitsForTheTreesRestartVerdict(t *testing.T) {
	s, _, n := vanishedRig(t)
	believeEnds(s)
	if len(s.history.Pending) != 0 {
		t.Fatalf("wrote a record while the Tree had not decided (%d)", len(s.history.Pending))
	}
	if _, waiting := s.history.Ends["worker"]; !waiting {
		t.Fatal("the pending end was dropped before the Tree decided")
	}
	// The Tree marks it on a later poll.
	n.StoppedByRestart = true
	s.agents.Polls++
	s.settleEnds()
	if len(s.history.Pending) != 0 || len(s.history.Ends) != 0 {
		t.Errorf("after the mark: %d records, %d pending", len(s.history.Pending), len(s.history.Ends))
	}

	// The other way: the Tree decides it ended and drops the node.
	s2, h2, _ := vanishedRig(t)
	believeEnds(s2)
	delete(h2.nodes, "s1")
	s2.agents.Polls++
	s2.settleEnds()
	if len(s2.history.Pending) != 1 {
		t.Errorf("after the Tree dropped the node: %d records, want 1", len(s2.history.Pending))
	}
}

// An agent the owner stopped from Arbor, and one that is not Arbor's to
// restore (no conversation id, a Codex agent), keep their records.
func TestRestartVerdictOnlyHoldsBackWhatTheTreeCouldMark(t *testing.T) {
	for name, mutate := range map[string]func(n *tree.Node){
		"no conversation to resume": func(n *tree.Node) { n.ResumeID = "" },
		"paused":                    func(n *tree.Node) { n.Paused = true },
		"ended by you":              func(n *tree.Node) { n.EndedByYou = true },
		"outside":                   func(n *tree.Node) { n.Outside = true },
		"codex":                     func(n *tree.Node) { n.AgentRuntime = tree.RuntimeCodex },
		"no tmux session":           func(n *tree.Node) { n.Process.TmuxSession = "" },
	} {
		t.Run(name, func(t *testing.T) {
			s, _, n := vanishedRig(t)
			mutate(n)
			believeEnds(s)
			want := 1
			if name == "paused" {
				want = 0
			}
			if len(s.history.Pending) != want {
				t.Errorf("%d records, want %d", len(s.history.Pending), want)
			}
		})
	}
}
