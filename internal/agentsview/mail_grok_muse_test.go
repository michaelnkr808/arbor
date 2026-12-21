package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestRunningGrokBuildAndMuseCodeAgentsAreOnTheTeamReachedByArborSend(t *testing.T) {
	for _, c := range []struct{ id, name string }{{programs.IDGrok, "gk1"}, {programs.IDMuse, "mu1"}} {
		k := programs.ByID(c.id)
		r := newBranchRig(t, k.Runtime)
		pane := CodexPane{Name: c.name, Runtime: k.Runtime, State: CodexIdle, Path: r.alpha.Path, PaneID: "%1", ProjectID: r.alpha.ID, ProjectName: r.alpha.Name, Found: true}
		r.s.agents.BasicPanes = []CodexPane{pane}
		members := r.s.teamMembers()[r.alpha.ID]
		found := false
		for _, ag := range members {
			if ag.Name == c.name {
				found = true
				if !ag.Send {
					t.Errorf("%s: %s is not reached by arbor send: %+v", k.Name, c.name, ag)
				}
			}
		}
		if !found {
			t.Fatalf("%s: members %+v", k.Name, members)
		}
		r.s.team.members = map[string][]teamAgent{r.alpha.ID: members}
		if text := r.s.teamText(r.alpha.ID); !strings.Contains(text, "- "+c.name+" (arbor send "+c.name+"): ") {
			t.Errorf("%s: team file:\n%s", k.Name, text)
		}
		other := pane
		other.Runtime = programs.ByID(programs.IDAntigravity).Runtime
		r.s.agents.BasicPanes = []CodexPane{other}
		if r.s.teamPaneRunning(c.name, k) {
			t.Errorf("%s: an Antigravity pane of the same name counts as its running pane", k.Name)
		}
		r.s.agents.BasicPanes = nil
		for _, ag := range r.s.teamMembers()[r.alpha.ID] {
			if ag.Name == c.name {
				t.Errorf("%s: an agent with no running pane is on the team", k.Name)
			}
		}
	}
}
