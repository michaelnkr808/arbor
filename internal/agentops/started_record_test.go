package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// An agent Arbor started that an earlier run (or another window) adopted as
// one it did not start: once the Agents view proves it Arbor's own (its marks,
// agentsview recogniseOwn), the very node that held it gets the record of an
// agent Arbor started.

// recognisedEntry is "api-reviewer" listed as Arbor's own, with what its
// launch says, in the conversation sid as process pid.
func recognisedEntry(sid string, pid int, start string) AgentEntry {
	return AgentEntry{
		Key: "claude:term-" + sid, Runtime: tree.RuntimeClaude, ID: "term-" + sid, Name: "api-reviewer", State: "idle", TmuxName: "api-reviewer",
		PID: pid, ProcStart: start, SessionID: sid, Cwd: "/work/api", Pane: "%40",
		StartedHere: true, StartedPane: "%40", StartedPID: pid, StartedModel: "opus", StartedDir: "/work/api",
		StartedRole: "Reviewer", StartedEffort: "high", StartedPermission: "acceptEdits",
	}
}

func TestAnAdoptedAgentProvenArborsOwnGetsItsRecordOnTheSameNode(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	o := outsideEntry("sid-r", 4200, startA, "/work/api", "idle")
	o.TmuxName, o.TmuxSession, o.Pane, o.PanePID = "api-reviewer", "api-reviewer", "%40", 4200
	polled(h, o)
	st.SyncClaudeNodes(time.Now())
	adopted := outsideNodes(h)
	if len(adopted) != 1 {
		t.Fatalf("outside nodes = %d", len(adopted))
	}
	id := adopted[0].ID

	polled(h, recognisedEntry("sid-r", 4200, startA))
	saves := h.saves
	st.SyncClaudeNodes(time.Now())
	n := h.tree.Get(id)
	if n == nil || n.Outside || n.Process.ClaudePID != 0 {
		t.Fatalf("the node = %+v, want the same node, no longer outside", n)
	}
	if n.Process.TmuxSession != "api-reviewer" || n.Process.TmuxPane != "%40" || n.Process.TmuxPID != 4200 || !n.Kept || n.Process.ClaudeStart != startA || n.ResumeID != "sid-r" {
		t.Errorf("the record = session %q pane %q pid %d kept %v start %q resume %q", n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.Kept, n.Process.ClaudeStart, n.ResumeID)
	}
	if n.AgentModel != "opus" || n.AgentRole != "Reviewer" || n.AgentEffort != "high" || n.AgentPermission != "acceptEdits" || n.ClaudeCwd != "/work/api" {
		t.Errorf("what it was launched with: model %q role %q effort %q permission %q folder %q", n.AgentModel, n.AgentRole, n.AgentEffort, n.AgentPermission, n.ClaudeCwd)
	}
	if h.saves == saves {
		t.Error("the record was not saved")
	}
	agents := 0
	for _, x := range h.tree.State().Nodes {
		if x.Type == tree.NodeAgent {
			agents++
		}
	}
	if agents != 1 {
		t.Errorf("%d agent nodes, want the one", agents)
	}
	// After a restart of Arbor with no memory and no proof, it is listed as
	// outside again: the record keeps it Arbor's own.
	polled(h, o)
	st.SyncClaudeNodes(time.Now())
	if n.Outside {
		t.Error("the recorded agent became outside again")
	}
}

// A node of the same conversation that recorded another process is another
// agent: it ends, and the recognised one gets a record of its own.
func TestAnAdoptedNodeOfAnotherProcessIsNotTakenOver(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	o := outsideEntry("sid-r", 4100, startB, "/work/api", "idle")
	polled(h, o)
	st.SyncClaudeNodes(time.Now())
	old := outsideNodes(h)[0]

	polled(h, recognisedEntry("sid-r", 4200, startA))
	st.SyncClaudeNodes(time.Now())
	if old.Outside || old.Process.TmuxPID == 4200 || old.ClaudeID == "term-sid-r" {
		t.Errorf("the other process's node was taken over: %+v", old)
	}
	n := nodeWithKey(t, h, "claude:term-sid-r")
	if n == old || n.Outside || n.Process.TmuxPID != 4200 || n.Process.TmuxSession != "api-reviewer" || !n.Kept {
		t.Errorf("the recognised agent's node = %+v", n)
	}
}
