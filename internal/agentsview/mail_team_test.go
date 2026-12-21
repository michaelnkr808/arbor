package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestARunningCodexAgentIsOnTheTeamReachedByArborSend(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeCodex)
	r.s.agents.CodexPanes = []CodexPane{{Name: "cx1", State: CodexIdle, Path: r.alpha.Path, PaneID: "%1", ProjectID: r.alpha.ID, ProjectName: r.alpha.Name, Found: true}}
	members := r.s.teamMembers()[r.alpha.ID]
	var found []string
	for _, ag := range members {
		found = append(found, ag.Name)
		if ag.Name == "cx1" && !ag.Send {
			t.Errorf("cx1 is not reached by arbor send: %+v", ag)
		}
	}
	if !strings.Contains(strings.Join(found, " "), "cx1") {
		t.Fatalf("members %q", found)
	}
	r.s.team.members = map[string][]teamAgent{r.alpha.ID: members}
	if text := r.s.teamText(r.alpha.ID); !strings.Contains(text, "- cx1 (arbor send cx1): ") {
		t.Errorf("team file:\n%s", text)
	}
	r.s.agents.CodexPanes = nil
	for _, ag := range r.s.teamMembers()[r.alpha.ID] {
		if ag.Name == "cx1" {
			t.Errorf("a Codex agent with no running pane is on the team")
		}
	}
}
