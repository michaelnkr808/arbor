package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestSpecialistOnACodexAgentSaysItsLinesComeAtCloseOrStart(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeCodex)
	r.s.agents.CodexPanes = []CodexPane{{Name: "cx1", State: CodexIdle, Path: r.alpha.Path, PaneID: "%1", ProjectID: r.alpha.ID, ProjectName: r.alpha.Name, Found: true}}
	if err := r.h.ws.SetProjectLead(r.alpha.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	r.s.reloadProjectInMemory(r.alpha.ID)
	found := false
	for _, row := range r.s.agentRowsWith(false) {
		if row.TmuxName == "cx1" {
			r.s.agents.CursorKey, found = row.Key, true
		}
	}
	if !found {
		t.Fatal("no Codex row")
	}
	got := r.s.SetProjectSpecialist()
	if !strings.HasSuffix(got, "It gets its position's lines on its next :close or start.") || strings.Contains(got, ":restart") {
		t.Errorf("notice %q", got)
	}
}

func TestALeadSwapWithACodexAgentSaysWhenEachGetsItsLines(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeCodex)
	r.s.agents.CodexPanes = []CodexPane{{Name: "cx1", State: CodexIdle, Path: r.alpha.Path, PaneID: "%1", ProjectID: r.alpha.ID, ProjectName: r.alpha.Name, Found: true}}
	if err := r.h.ws.SetProjectLead(r.alpha.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	r.s.reloadProjectInMemory(r.alpha.ID)
	r.s.agents.Prompt.swap = &leadSwap{ProjectID: r.alpha.ID, Name: "cx1", Old: "boss"}
	r.s.answerLeadSwap("y")
	if !strings.HasSuffix(r.h.notice, "cx1 gets its new position's lines on its next :close or start, boss on its next start or :restart.") {
		t.Errorf("notice %q", r.h.notice)
	}
}
