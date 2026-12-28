package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func skipTagOf(s *State, k programs.Kind, name string) string {
	p := CodexPane{Name: name, PaneID: "%8", Runtime: k.Runtime}
	switch {
	case k.ID == programs.IDClaudeCode:
		session := claudecode.Session{ID: "skipper", PID: 4343, State: claudecode.StateIdle}
		s.agents.TmuxNames = map[string]string{"skipper": name}
		s.agents.TmuxPanes = map[string]string{"skipper": "%8"}
		s.agents.PanePIDs = map[string]int{"skipper": 4343}
		return s.sessionRow(s.readWhoFacts(), session).Tag
	case k.ID == programs.IDCodex:
		return s.codexRow(p).Tag
	case k.IsOpenCode():
		return s.openCodeRow(p).Tag
	}
	return s.basicRow(p).Tag
}

func TestEveryProgramWithASkipFlagTagsItsRowFromTheStartOrTheRecord(t *testing.T) {
	for _, k := range programs.All() {
		want := ""
		if k.Launch().SkipFlag != "" {
			want = "skip"
		}
		if k.IsOpenCode() != (want == "") {
			t.Errorf("%s: skip flag %q", k.Name, k.Launch().SkipFlag)
		}
		for _, skip := range []bool{true, false} {
			expect := ""
			if skip {
				expect = want
			}
			r := newStartRig(t)
			r.s.agents.Started["keen"] = StartedAgent{Skip: skip, Program: k.Program, Pane: "%8", PID: 4343}
			if got := skipTagOf(r.s, k, "keen"); got != expect {
				t.Errorf("%s started skip %v: tag %q, want %q", k.Name, skip, got, expect)
			}
			delete(r.s.agents.Started, "keen")
			n, err := r.h.tree.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
			if err != nil {
				t.Fatal(err)
			}
			n.AgentRuntime, n.SkipPermissions = k.Runtime, skip
			n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "keen", "%8", 4343
			if got := skipTagOf(r.s, k, "keen"); got != expect {
				t.Errorf("%s recorded skip %v: tag %q, want %q", k.Name, skip, got, expect)
			}
			n.Process.TmuxPane = "%9"
			if got := skipTagOf(r.s, k, "keen"); got != "" {
				t.Errorf("%s: the record of another pane tagged the row %q", k.Name, got)
			}
		}
	}
}
