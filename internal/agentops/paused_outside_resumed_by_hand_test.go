package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func pausedHandStarted(t *testing.T) (*State, *fakeHost, *tree.Node) {
	t.Helper()
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	nodes := outsideNodes(h)
	if len(nodes) != 1 {
		t.Fatalf("outside nodes = %d, want 1", len(nodes))
	}
	n := nodes[0]
	st.handleOutsideStop(outsideStopMsg{NodeID: n.ID, Project: h.Project().ID})
	if !n.Paused || n.Outside {
		t.Fatalf("not paused: %+v", n)
	}
	polled(h)
	st.SyncClaudeNodes(time.Now())
	return st, h, n
}

func recordsOf(h *fakeHost, conv string) []*tree.Node {
	var out []*tree.Node
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.ResumeID == conv {
			out = append(out, n)
		}
	}
	return out
}

func TestAPausedHandStartedAgentContinuedByHandIsItsOwnRecordRunningAgain(t *testing.T) {
	st, h, paused := pausedHandStarted(t)
	polled(h, outsideEntry("sid-1", 5151, startB, "/work/repo", "working"))
	for range 3 {
		st.SyncClaudeNodes(time.Now())
	}
	recs := recordsOf(h, "sid-1")
	if len(recs) != 1 {
		for _, n := range recs {
			t.Logf("record %s paused=%v outside=%v pid=%d", n.ID, n.Paused, n.Outside, n.Process.ClaudePID)
		}
		t.Fatalf("the conversation has %d records, want one", len(recs))
	}
	n := recs[0]
	if n.ID != paused.ID || n.Paused || !n.Outside || n.Process.ClaudePID != 5151 || n.Process.ClaudeStart != startB || n.Status == tree.StatusKilled {
		t.Errorf("the record after the hand resume: %+v", n)
	}
	if n.ClaudeState != "working" || n.LiveKey != "claude:term-sid-1" {
		t.Errorf("the record does not follow the running agent: state %q key %q", n.ClaudeState, n.LiveKey)
	}
}

func TestAPausedHandStartedAgentStaysPausedBesideAnotherConversation(t *testing.T) {
	st, h, paused := pausedHandStarted(t)
	polled(h, outsideEntry("sid-9", 5151, startB, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	if !paused.Paused || paused.Outside {
		t.Errorf("the paused record took another conversation: %+v", paused)
	}
	if recs := recordsOf(h, "sid-9"); len(recs) != 1 || recs[0].ID == paused.ID {
		t.Errorf("the other conversation has records %v", recs)
	}
}
