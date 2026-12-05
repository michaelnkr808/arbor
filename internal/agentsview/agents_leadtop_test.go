package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// agentNames lists the agent rows (no headings) of one project, in order.
func agentNames(s *State, projectID string) []string {
	var out []string
	for _, r := range s.AgentRows() {
		if r.ProjectID == projectID && !r.Head && !r.Header && r.Key != "" {
			out = append(out, r.Name)
		}
	}
	return out
}

// The lead comes first in its project even with no workers, when it would sort
// last by name and by state (idle while another agent works).
func TestLeadWithoutWorkersIsFirstInItsProject(t *testing.T) {
	s, _, alpha, _ := newState(t)
	place(s, map[string]workspace.Project{"a": alpha, "b": alpha, "z": alpha},
		session("a", claudecode.StateWorking), session("b", claudecode.StateWorking), session("z", claudecode.StateIdle))
	if got := agentNames(s, alpha.ID); len(got) != 3 || got[0] != "a" {
		t.Fatalf("before a lead: %q", got)
	}
	s.setLeadInMemory(alpha.ID, "z")
	got := agentNames(s, alpha.ID)
	if len(got) != 3 || got[0] != "z" || got[1] != "a" || got[2] != "b" {
		t.Errorf("the lead is not first, then desk order: %q", got)
	}
}

// A lead in one project does not move an agent of the same name in another.
func TestLeadOfOneProjectDoesNotMoveSameNameInAnother(t *testing.T) {
	s, _, alpha, beta := newState(t)
	place(s, map[string]workspace.Project{"a1": alpha, "z1": alpha, "a2": beta, "z2": beta},
		sessions("a1", "z1", "a2", "z2")...)
	s.agents.Sessions[1].Name, s.agents.Sessions[3].Name = "zed", "zed"
	s.agents.Sessions[0].Name, s.agents.Sessions[2].Name = "amy", "amy"
	s.agents.TmuxNames = map[string]string{"a1": "amy", "z1": "zed", "a2": "amy", "z2": "zed"}
	s.setLeadInMemory(alpha.ID, "zed")
	if got := agentNames(s, alpha.ID); len(got) != 2 || got[0] != "zed" {
		t.Errorf("alpha: %q", got)
	}
	if got := agentNames(s, beta.ID); len(got) != 2 || got[0] != "amy" {
		t.Errorf("beta has no lead and keeps its order: %q", got)
	}
}

func sessions(ids ...string) []claudecode.Session {
	var out []claudecode.Session
	for _, id := range ids {
		out = append(out, session(id, claudecode.StateIdle))
	}
	return out
}
