package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// :restart in the first seconds after a resume said "not idle
// (starting)": the agent's row is the "starting" row Arbor keeps until a
// poll lists the process it started. It says to try again in a moment.
func TestRestartOfAStartingRowSaysToWait(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	row := RestartRow{Key: "tmux:parent", Name: "parent", TmuxName: "parent", State: "starting", Runtime: tree.RuntimeClaude}
	run := r.st.planRestart([]RestartRow{row})
	if len(run.Items) != 0 || len(run.Skipped) != 1 {
		t.Fatalf("plan: items %+v, skipped %+v", run.Items, run.Skipped)
	}
	if why := run.Skipped[0].Why; strings.Contains(why, "not idle") || !strings.Contains(why, "moment") {
		t.Errorf("a starting row is skipped as %q, want a word to try again in a moment", why)
	}

	late := RestartRow{Key: "tmux:parent", Name: "parent", TmuxName: "parent", State: "not finished starting", Runtime: tree.RuntimeClaude}
	if run := r.st.planRestart([]RestartRow{late}); len(run.Skipped) != 1 || !strings.Contains(run.Skipped[0].Why, "Enter opens it") {
		t.Errorf("a starting row past a start's time: %+v", run.Skipped)
	}
}
