package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func endInWindow(t *testing.T, s *State, f agentFacts) {
	t.Helper()
	s.history.Known = map[string]agentFacts{"duo": f}
	s.HistoryListener([]common.AgentEvent{{Kind: common.EventFinished, Name: "duo", Tmux: "duo"}})
	for _, msg := range recordsOf(t, s) {
		if msg.Err != nil {
			t.Fatal(msg.Err)
		}
	}
	s.history.Pending = nil
}

func TestTwoWindowsWriteOneLineForOneEnd(t *testing.T) {
	first, h1, _, _ := newState(t)
	second, h2, _, _ := newState(t)
	h2.ws = h1.ws
	f := agentFacts{SessionID: "l1", Conversation: "conv-a", Name: "duo", ProjectName: "alpha", Runtime: runtimeClaude, Background: true, Process: "pid 5 100", Started: time.Now().Add(-time.Hour).Round(0)}
	endInWindow(t, first, f)
	endInWindow(t, second, f)
	recs, err := h1.ws.ReadHistory(first.HistoryNow().Format(workspace.DayLayout))
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 {
		t.Fatalf("one end seen by two windows wrote %d lines: %+v", len(recs), recs)
	}
}
