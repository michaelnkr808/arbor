package agentops

import (
	"testing"
)

func unprovenListing(name string) AgentEntry {
	e := wrappedStart(name, "conv-w", "%1", 900, 901)
	e.StartedHere, e.StartedPane, e.StartedPID, e.StartedStart, e.StartedServer = false, "", 0, "", ""
	e.ProcStart = ""
	return e
}

func TestAWrappedClaudeNotYetToldApartMakesNoSecondRecordBesideItsStartRecord(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900)
	wt := worktreeStartRecord(t, h, "cwt", "%1", 900)
	wt.WorktreePath, wt.WorktreeBranch = "/wt/cwt", "arbor/cwt"
	h.asked = map[int]bool{900: true}
	polled(h, unprovenListing("cwt"))
	syncTimes(st, 1)
	if nodes := agentNodes(h); len(nodes) != 1 {
		t.Fatalf("a claude with no start time and no proof got a record beside its start record: %d records", len(nodes))
	}
	h.asked = nil
	alive(h, 901)
	e := listedAs("marks", "cwt")
	polled(h, e)
	syncTimes(st, 3)
	n := oneRecordOf(t, h, 4)
	if n != wt || n.Process.TmuxPID != 900 || n.Process.AgentPID != 901 || n.ClaudeID != e.ID || n.WorktreePath != "/wt/cwt" {
		t.Errorf("record %s tmux %d agent %d id %q worktree %q", n.ID, n.Process.TmuxPID, n.Process.AgentPID, n.ClaudeID, n.WorktreePath)
	}
}

func TestAListingThatNeverGetsAStartTimeGetsItsRecordAfterAFewPolls(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900)
	worktreeStartRecord(t, h, "cnever", "%1", 900)
	h.asked = map[int]bool{900: true}
	e := unprovenListing("cnever")
	polled(h, e)
	syncTimes(st, unprovenWaitPolls)
	if nodes := agentNodes(h); len(nodes) != 1 {
		t.Fatalf("%d records within the first %d polls, want only the start record", len(nodes), unprovenWaitPolls)
	}
	syncTimes(st, 1)
	if nodes := agentNodes(h); len(nodes) != 2 || nodeWithKey(t, h, e.Key) == nil {
		t.Fatalf("%d records after %d polls with no start time, want the listing's own beside the start record", len(nodes), unprovenWaitPolls+1)
	}
	syncTimes(st, 10)
	if nodes := agentNodes(h); len(nodes) != 2 {
		t.Errorf("%d records ten polls later, want 2", len(nodes))
	}
}

func TestAListingWithNoStartTimeAndNoStartRecordInItsPaneGetsItsRecordAtOnce(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900)
	h.asked = map[int]bool{900: true}
	polled(h, unprovenListing("calone"))
	syncTimes(st, 1)
	if nodes := agentNodes(h); len(nodes) != 1 {
		t.Errorf("%d records after one poll, want 1 as before", len(nodes))
	}
}
