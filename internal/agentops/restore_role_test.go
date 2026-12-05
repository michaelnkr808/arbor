package agentops

import (
	"testing"
	"time"
)

// The identity an agent was started with is saved on its node, and the restore
// reads it from there.
func TestTheStartRecordsTheIdentityAndRestoreReadsIt(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	e := listedOwn("keen", "a", "S1", "/p")
	e.StartedHere, e.StartedPane, e.StartedPID = true, "%1", 100
	e.StartedRole, e.StartedEffort, e.StartedPermission = "Lead", "high", "plan"
	polled(h, e)
	st.SyncClaudeNodes(time.Now())
	n := nodeWithKey(t, h, e.Key)
	if n.AgentRole != "Lead" || n.AgentEffort != "high" || n.AgentPermission != "plan" {
		t.Fatalf("node = %+v", n)
	}
	it, why := st.restoreItemFor(n)
	if why != "" {
		t.Fatal(why)
	}
	if it.Spec.Role != "Lead" || it.Spec.Effort != "high" || it.Spec.Permission != "plan" {
		t.Errorf("spec = %+v", it.Spec)
	}
}
