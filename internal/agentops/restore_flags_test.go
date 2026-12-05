package agentops

import (
	"testing"
	"time"
)

// The owner's extra flags an agent was started with are saved on its node, and
// every start again reads them from there. A node with no such field (an old
// file) restores as before.
func TestTheStartRecordsTheExtraFlagsAndRestoreReadsThem(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	e := listedOwn("keen", "a", "S1", "/p")
	e.StartedHere, e.StartedPane, e.StartedPID = true, "%1", 100
	e.StartedFlags = "--add-dir /data --verbose"
	polled(h, e)
	st.SyncClaudeNodes(time.Now())
	n := nodeWithKey(t, h, e.Key)
	if n.AgentFlags != "--add-dir /data --verbose" {
		t.Fatalf("node flags = %q", n.AgentFlags)
	}
	it, why := st.restoreItemFor(n)
	if why != "" {
		t.Fatal(why)
	}
	if it.Spec.Flags != n.AgentFlags {
		t.Errorf("restore spec flags = %q", it.Spec.Flags)
	}
	n.AgentFlags = "" // an old record
	if it, why := st.restoreItemFor(n); why != "" || it.Spec.Flags != "" {
		t.Errorf("an old record: flags %q, %q", it.Spec.Flags, why)
	}
}

// An agent found again by its marks after Arbor was started again has no start
// record, so its entry names no flags: the node keeps the ones it saved.
func TestAnEntryWithNoFlagsDoesNotBlankTheSavedOnes(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	e := listedOwn("keen", "a", "S1", "/p")
	e.StartedHere, e.StartedPane, e.StartedPID = true, "%1", 100
	e.StartedFlags = "--verbose"
	polled(h, e)
	st.SyncClaudeNodes(time.Now())
	n := nodeWithKey(t, h, e.Key)
	e.StartedFlags = "" // the recognised-by-marks entry
	polled(h, e)
	st.SyncClaudeNodes(time.Now())
	if n.AgentFlags != "--verbose" {
		t.Errorf("the saved flags were blanked: %q", n.AgentFlags)
	}
}
