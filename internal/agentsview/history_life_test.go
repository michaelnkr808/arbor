package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
)

func recordsOf(t *testing.T, s *State) []HistoryDoneMsg {
	t.Helper()
	var out []HistoryDoneMsg
	for _, cmd := range s.history.Pending {
		msg, ok := cmd().(HistoryDoneMsg)
		if !ok {
			t.Fatalf("a queued record answered %T", msg)
		}
		out = append(out, msg)
	}
	return out
}

func finishThenVanish(t *testing.T, first, second agentFacts) *State {
	t.Helper()
	s, _, _, _ := newState(t)
	s.history.Known = map[string]agentFacts{"worker": first}
	s.HistoryListener([]common.AgentEvent{{Kind: common.EventFinished, Name: "worker", Tmux: "worker"}})
	s.history.Known = map[string]agentFacts{"worker": second}
	s.agents.Polls = 10
	s.HistoryListener([]common.AgentEvent{{Kind: common.EventEnded, Name: "worker", Tmux: "worker"}})
	believeEnds(s)
	return s
}

func TestAReusedNameWithoutAConversationGetsItsOwnRecord(t *testing.T) {
	first := agentFacts{Name: "worker", ProjectName: "alpha", Runtime: runtimeCodex, Background: true, Process: "tmux 1"}
	second := first
	second.Process = "tmux 2"
	recs := recordsOf(t, finishThenVanish(t, first, second))
	if len(recs) != 2 || recs[0].Rec.HowItEnded != "finished" || recs[1].Rec.HowItEnded != "vanished" {
		t.Fatalf("records = %+v, want the first finished and the second vanished", recs)
	}
	if recs[0].Rec.Conversation != "" || recs[1].Rec.Conversation != "" {
		t.Errorf("an agent with no conversation got one: %+v", recs)
	}
}

func TestANewConversationInTheSameProcessAddsNoLine(t *testing.T) {
	first := agentFacts{SessionID: "l1", Conversation: "conv-a", Name: "worker", ProjectName: "alpha", Runtime: runtimeClaude, Background: true, Process: "pid 5 100"}
	second := first
	second.SessionID, second.Conversation = "l2", "conv-b"
	recs := recordsOf(t, finishThenVanish(t, first, second))
	if len(recs) != 1 || recs[0].Rec.Conversation != "conv-a" || recs[0].Rec.HowItEnded != "finished" {
		t.Fatalf("records = %+v, want only the finish, in the conversation it finished in", recs)
	}
}

func TestAReusedNameInANewProcessGetsItsOwnRecord(t *testing.T) {
	first := agentFacts{SessionID: "l1", Conversation: "conv-a", Name: "worker", ProjectName: "alpha", Runtime: runtimeClaude, Background: true, Process: "pid 5 100"}
	second := first
	second.SessionID, second.Conversation, second.Process = "l2", "conv-b", "pid 6 200"
	recs := recordsOf(t, finishThenVanish(t, first, second))
	if len(recs) != 2 || recs[1].Rec.Conversation != "conv-b" || recs[1].Rec.HowItEnded != "vanished" {
		t.Fatalf("records = %+v, want a second record for the new process", recs)
	}
}
