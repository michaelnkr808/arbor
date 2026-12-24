package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func paneOfProgram(t *testing.T, runtime string) (*State, *fakeHost) {
	t.Helper()
	s, h, alpha, _ := newState(t)
	s.agents.BasicPanes = []CodexPane{{Name: "ag", Runtime: runtime, State: CodexIdle, PaneID: "%7", Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true}}
	s.PointAgentsAt(programs.ByRuntime(runtime).RowKey("ag"))
	return s, h
}

func TestDOnAnAgentStartedByHandSaysItIsNotBuilt(t *testing.T) {
	for _, runtime := range []string{"grok", "agy", "muse"} {
		s, h := paneOfProgram(t, runtime)
		k := programs.ByRuntime(runtime)
		s.cycleDiff(k.RowKey("ag"))
		if h.notice != k.Lacks(programs.HandStartedDiff) {
			t.Errorf("%s: %q", k.Name, h.notice)
		}
	}
}

func TestMarkingASpecialistSaysWhenItsProgramIsTold(t *testing.T) {
	for _, runtime := range []string{"grok", "agy", "muse"} {
		s, h := paneOfProgram(t, runtime)
		k := programs.ByRuntime(runtime)
		id := s.agents.BasicPanes[0].ProjectID
		if err := h.ws.SetProjectLead(id, "boss"); err != nil {
			t.Fatal(err)
		}
		s.reloadProjectInMemory(id)
		got := s.SetProjectSpecialist()
		if strings.Contains(got, "or :restart.") || !strings.Contains(got, k.Lacks(programs.PlainStart)) || !strings.HasSuffix(got, "on its next :close or start.") {
			t.Errorf("%s: %q", k.Name, got)
		}
	}
}

func TestMakingALeadSaysWhoReadsTheBrief(t *testing.T) {
	s, _, alpha, _ := newState(t)
	s.agents.CodexPanes = []CodexPane{{Name: "cx", State: CodexIdle, PaneID: "%7", Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true}}
	s.PointAgentsAt(programs.CodexKey("cx"))
	got := s.SetProjectLead()
	if strings.Contains(got, "; agents started from now on read it") || !strings.Contains(got, programs.Without(programs.PlainStart)) {
		t.Errorf("%q", got)
	}
}
