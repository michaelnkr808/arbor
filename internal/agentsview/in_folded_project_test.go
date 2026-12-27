package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

func TestAnAgentIsInAFoldedProjectWhenOneAroundItIsFolded(t *testing.T) {
	r, parent, sub, _ := startProjectRig(t)
	groupPoll(r, []claudecode.Session{groupSession("in-sub", sub.Path, claudecode.StateIdle)})
	for _, id := range []string{parent.ID, sub.ID} {
		if r.s.InFoldedProject("claude:in-sub") {
			t.Fatal("folded before anything was")
		}
		r.s.setFolded(id, true)
		if !r.s.InFoldedProject("claude:in-sub") {
			t.Errorf("not in a folded project with %s folded", id)
		}
		r.s.setFolded(sub.ID, false)
	}
}
