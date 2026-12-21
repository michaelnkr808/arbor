package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestARunningAntigravityAgentIsOnTheTeamWithoutASendLine(t *testing.T) {
	k := programs.ByID(programs.IDAntigravity)
	r := newBranchRig(t, k.Runtime)
	r.s.agents.BasicPanes = []CodexPane{{Name: "ag1", Runtime: k.Runtime, State: CodexIdle, Path: r.alpha.Path, PaneID: "%1", ProjectID: r.alpha.ID, ProjectName: r.alpha.Name, Found: true}}
	members := r.s.teamMembers()[r.alpha.ID]
	found := false
	for _, ag := range members {
		if ag.Name == "ag1" {
			found = true
			if ag.Send || !ag.NoMail {
				t.Errorf("ag1: %+v", ag)
			}
		}
	}
	if !found {
		t.Fatalf("members %+v", members)
	}
	r.s.team.members = map[string][]teamAgent{r.alpha.ID: members}
	text := r.s.teamText(r.alpha.ID)
	if !strings.Contains(text, "- ag1 (cannot receive messages): ") || strings.Contains(text, "arbor send ag1") || strings.Contains(text, "message it as ag1") {
		t.Errorf("team file:\n%s", text)
	}
	r.s.agents.BasicPanes = nil
	for _, ag := range r.s.teamMembers()[r.alpha.ID] {
		if ag.Name == "ag1" {
			t.Errorf("an Antigravity agent with no running pane is on the team")
		}
	}
}
