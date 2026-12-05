package agentops

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Review: an agent the owner deleted (d) whose
// conversation is listed again must not come back: the deleted record stays
// ended, and the listing gets a node of its own.
func TestADeletedAgentIsNotRevivedWhenItsConversationIsListedAgain(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := startedNode(t, h, tree.RootID, "arbor-fix", "sess-1", "arbor-fix", "idle")
	polled(h, lead("sess-1", "arbor-fix", "idle"))
	st.SyncClaudeNodes(time.Now())
	st.finishDelete(n, "")
	if !n.EndedByYou || n.Status != tree.StatusKilled {
		t.Fatalf("not deleted: %+v", n)
	}
	syncTimes(st, 2) // still listed under its key
	if n.Status != tree.StatusKilled || !n.EndedByYou {
		t.Errorf("the deleted record came back: %+v", n)
	}
	var live []string
	for _, o := range h.tree.State().Nodes {
		if o.Type == tree.NodeAgent && o.ClaudeID == "sess-1" && o.Status != tree.StatusKilled {
			live = append(live, o.ID)
		}
	}
	if len(live) != 1 || live[0] == n.ID {
		t.Errorf("live nodes for the listing: %v (deleted record %s)", live, n.ID)
	}
}

// Review: a poll that began before Arbor wrote a record's
// process (a start, R or :close meanwhile) could not have listed it, so it
// counts no miss against it, however many such polls come back late.
func TestAPollThatBeganBeforeAWriteDoesNotMissTheRecord(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := ownAgent(t, h, "keen", "tmux:keen", t.TempDir())
	n.ResumeID = "conv-k"
	began := time.Now().Add(-5 * time.Second)
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: h.server, Session: "keen", ID: "%1", First: tracking.Proc{PID: 4100, Start: "S4100"}}, At: time.Now()})
	polled(h) // the poll's list does not have it yet
	for i := 0; i < 5; i++ {
		st.SyncClaudeNodes(began)
	}
	if n.Status == tree.StatusKilled || n.StoppedByRestart || h.misses[n.ID] != 0 {
		t.Errorf("polls older than the write judged the record: status %s stopped %v misses %d", n.Status, n.StoppedByRestart, h.misses[n.ID])
	}
	// A poll that began after the write does count.
	st.SyncClaudeNodes(time.Now().Add(time.Second))
	if h.misses[n.ID] != 1 {
		t.Errorf("a poll after the write: %d misses, want 1", h.misses[n.ID])
	}
}

// Review: a record of an earlier build (no start time) whose pid a
// reboot gave to another process waited for ever, never ended and never
// offered by R. It waits a bounded number of polls, then counts as gone.
func TestALegacyRecordOnAReusedPidIsOfferedForRAfterABoundedWait(t *testing.T) {
	st, h, n := restartedRig(t)
	n.Process.ClaudeStart = ""                        // an earlier build's record: no start time
	h.running = map[int]string{100: "S-someone-else"} // its pid runs, as another process
	syncTimes(st, 5)
	if n.StoppedByRestart || n.Status == tree.StatusKilled {
		t.Fatalf("judged before the wait was over: %+v", n)
	}
	syncTimes(st, legacyWaitPolls+3)
	if !n.StoppedByRestart {
		t.Errorf("still waiting after %d polls: %+v", legacyWaitPolls+8, n)
	}
}

// Regression: R in the second of two windows said "Not restored: hd: it
// is being restored in another Arbor window; ..." (a failure, cut after two
// names). It is a plain note naming every agent the other window restores.
func TestRInTheSecondWindowSaysTheOtherRestoresThem(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3)
	other := ownAgent(t, h, "bright", "term-b", t.TempDir())
	other.ResumeID, other.StoppedByRestart = "conv-b", true
	h.claimedElsewhere = map[string]bool{n.ResumeID: true, "conv-b": true}
	drain(t, st, st.BeginRestoreAll())
	drain(t, st, st.RestoreKey(keyOf("y")))
	if len(h.restores) != 0 {
		t.Fatalf("restored here too: %+v", h.restores)
	}
	if want := "Restored in the other Arbor window: "; !strings.HasPrefix(h.notice, want) || strings.Contains(h.notice, "Not restored") ||
		!strings.Contains(h.notice, "keen") || !strings.Contains(h.notice, "bright") {
		t.Errorf("notice %q", h.notice)
	}
}
