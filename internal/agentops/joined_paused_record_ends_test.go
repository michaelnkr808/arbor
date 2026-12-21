package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func joinedByHand(t *testing.T) (*State, *fakeHost, *tree.Node) {
	t.Helper()
	st, h, paused := pausedHandStarted(t)
	polled(h, outsideEntry("sid-1", 5151, startB, "/work/repo", "working"))
	st.SyncClaudeNodes(time.Now())
	if recs := recordsOf(h, "sid-1"); len(recs) != 1 || recs[0].ID != paused.ID || recs[0].Paused || !recs[0].Outside {
		t.Fatalf("the hand resume did not join the paused record: %v", recs)
	}
	return st, h, paused
}

func pausedAgain(t *testing.T, h *fakeHost, n *tree.Node) {
	t.Helper()
	recs := recordsOf(h, "sid-1")
	if len(recs) != 1 || recs[0].ID != n.ID {
		t.Fatalf("the conversation has %d records, want the one record", len(recs))
	}
	p := n.Process
	if !n.Paused || n.Outside || !n.Kept || n.Status == tree.StatusKilled || n.ClaudeState != "paused" || n.ClaudeID != "" || n.LiveKey != "" ||
		p.TmuxPane != "" || p.TmuxPID != 0 || p.AgentPID != 0 || p.ClaudePID != 0 || p.ClaudeStart != "" || n.ResumeID != "sid-1" {
		t.Fatalf("the record is not paused as before the hand resume: %+v", n)
	}
}

func TestAJoinedRecordWhoseProcessEndsIsPausedAgainAndWResumesIt(t *testing.T) {
	st, h, n := joinedByHand(t)
	polled(h)
	polls := 0
	for ; polls < 10 && !n.Paused; polls++ {
		st.SyncClaudeNodes(time.Now())
		t.Logf("poll %d after the end: paused=%v outside=%v status=%s state=%q", polls+1, n.Paused, n.Outside, n.Status, n.ClaudeState)
	}
	pausedAgain(t, h, n)
	cmd := st.startOutsideResume(n)
	if cmd == nil {
		t.Fatalf("w did not resume the record: notice %q", h.notice)
	}
	msg, ok := cmd().(outsideResumeMsg)
	if !ok {
		t.Fatal("w's resume answered something else")
	}
	st.handleOutsideResume(msg)
	if len(h.resumes) != 1 || h.resumes[0].ID != "sid-1" || h.resumes[0].Dir != "/work/repo" {
		t.Fatalf("w started %+v, want the conversation sid-1 in /work/repo", h.resumes)
	}
	if n.Paused {
		t.Errorf("the record stays paused after w: %+v (notice %q)", n, h.notice)
	}
}

func TestAJoinedRecordPausedAgainJoinsTheNextHandResume(t *testing.T) {
	st, h, n := joinedByHand(t)
	polled(h)
	for range 10 {
		st.SyncClaudeNodes(time.Now())
	}
	pausedAgain(t, h, n)
	polled(h, outsideEntry("sid-1", 6161, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	recs := recordsOf(h, "sid-1")
	if len(recs) != 1 || recs[0].ID != n.ID || n.Paused || !n.Outside || n.Process.ClaudePID != 6161 {
		t.Errorf("the second hand resume: records %d, record %+v", len(recs), n)
	}
}

func TestAJoinedRecordWhoseConversationAnotherProcessTakesStaysTheOneRecord(t *testing.T) {
	st, h, n := joinedByHand(t)
	polled(h, outsideEntry("sid-1", 6161, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	recs := recordsOf(h, "sid-1")
	if len(recs) != 1 || recs[0].ID != n.ID || n.Paused || !n.Outside || n.Process.ClaudePID != 6161 || n.Status == tree.StatusKilled {
		for _, r := range recs {
			t.Logf("record %s paused=%v outside=%v status=%s pid=%d", r.ID, r.Paused, r.Outside, r.Status, r.Process.ClaudePID)
		}
		t.Errorf("another process in the conversation: records %d, want the one record following it", len(recs))
	}
}
