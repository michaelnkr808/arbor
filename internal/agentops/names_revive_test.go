package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// A script that starts an agent again with Arbor's own launch brings back its
// ended record (case "busy agent not recognised" in agent-tracking.md, endedRecordOf) only when its tmux name is free:
// when another record holds or keeps that name (case "name kept by a restart row" in agent-tracking.md), the
// ended record stays ended and the listing gets a record of its own.
func TestARelaunchRevivesItsEndedRecordOnlyUnderAFreeName(t *testing.T) {
	for _, taken := range []bool{false, true} {
		st, h := newState(t, newFakeProvider("x"))
		ended, err := h.tree.AddAgentNode(tree.RootID, "api-reviewer", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		ended.Kept, ended.ResumeID, ended.Process.TmuxSession, ended.AgentRuntime = true, "sid-r", "api-reviewer", tree.RuntimeClaude
		if err := h.tree.MarkClaudeRemoved(ended.ID); err != nil {
			t.Fatal(err)
		}
		if taken {
			other, err := h.tree.AddAgentNode(tree.RootID, "api-reviewer", tree.NodeAgent, "")
			if err != nil {
				t.Fatal(err)
			}
			other.Kept, other.Process.TmuxSession, other.Paused = true, "api-reviewer", true
		}
		polled(h, recognisedEntry("sid-r", 4200, startA))
		st.SyncClaudeNodes(time.Now())
		revived := ended.Status != tree.StatusKilled
		if revived == taken {
			t.Errorf("name taken %v: the ended record revived %v (%+v)", taken, revived, ended)
		}
		if taken && ended.Process.TmuxPID != 0 {
			t.Errorf("the ended record took the relaunch's process under a name another record keeps: %+v", ended)
		}
	}
}
