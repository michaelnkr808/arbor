package agentsview

import "testing"

// A start in a new worktree carries its pane in the worktree record; the
// trust check needs it (it was missed once: the row stayed "starting").
func TestAWorktreeStartRecordsItsPaneForTheTrustCheck(t *testing.T) {
	r := newBranchRig(t, "claude")
	r.s.HandleAgentStarted(AgentStartedMsg{Name: "a1", Wt: &WorktreeMade{Path: "/x/a1", Branch: "arbor/a1", Pane: "%7", PID: 4242}})
	st := r.s.agents.Started["a1"]
	if st.Pane != "%7" || st.PID != 4242 || st.Program != "claude" {
		t.Errorf("started = %+v", st)
	}
}
