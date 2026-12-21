package agentsview

import (
	"fmt"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestACodexIdentityStartIsRecordedAndKeptOnEveryRestart(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.run(t, r.s.startAgentWith(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, Name: "cx", Dir: r.alpha.Path, Effort: "high"}, r.alpha.ID, "", false, "Cx"))
	st, ok := r.s.agents.Started["cx"]
	if !ok || st.Role != "Cx" || st.Effort != "high" || st.Permission != "" || st.Flags != "" {
		t.Fatalf("the start's record: %+v", st)
	}
	recorded := func(when string, pane string, pid int) {
		t.Helper()
		r.s.agents.CodexPanes = []CodexPane{{Name: "cx", Path: r.alpha.Path, PaneID: pane, PanePID: pid, ProjectID: r.alpha.ID, Found: true, Runtime: tree.RuntimeCodex}}
		e := TreeEntry{Runtime: tree.RuntimeCodex, TmuxName: "cx"}
		r.s.startedByKey(&e)
		if !e.StartedHere || e.StartedRole != "Cx" {
			t.Errorf("%s: here %v role %q", when, e.StartedHere, e.StartedRole)
		}
	}
	recorded("start", st.Pane, st.PID)
	for round := 1; round <= 2; round++ {
		pane, pid := fmt.Sprintf("%%%d", 10+round), 500+round
		r.s.NoteRestarted(RestoreSpec{Runtime: tree.RuntimeCodex, Dir: r.alpha.Path, Name: "cx", Role: "Cx", Effort: "high", ProjectID: r.alpha.ID}, Restored{Name: "cx", Pane: pane, PID: pid})
		recorded(fmt.Sprintf(":restart %d", round), pane, pid)
	}
}
