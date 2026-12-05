package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// roleNode adds an agent record of tmux session name with an identity.
func roleNode(t *testing.T, tm *tree.Manager, name, role string) *tree.Node {
	t.Helper()
	n, err := tm.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Process.TmuxSession, n.AgentRole, n.AgentModel, n.Kept = name, role, role+"-model", true
	return n
}

// The role book reads every project's records, keyed by tmux name. A record
// that no longer stands for an agent (ended, here in the open project) never
// gives its identity to a live agent of the same name, and of two live
// records the one in the agent's own project wins.
func TestTheRoleBookTakesTheAgentsOwnLiveRecord(t *testing.T) {
	s, h, _, beta := newState(t)
	dead := roleNode(t, h.tree, "dup", "old-role")
	dead.Status = tree.StatusKilled
	other := tree.NewManager("root")
	roleNode(t, other, "dup", "lead")
	h.others = []ProjectTree{{ID: beta.ID, Tree: other}}
	s.syncRoles()
	if r, _ := s.roles.get("dup"); r.Role != "lead" {
		t.Fatalf("the book gave dup %+v, want the live record's identity, not the ended one's", r)
	}

	// Two live records: the one in the project the agent was started for wins
	// over the open project's.
	dead.Status = tree.StatusIdle
	s.syncRoles()
	if r, _ := s.roles.get("dup"); r.Role != "old-role" {
		t.Fatalf("with its project unknown the open project's record should win, got %+v", r)
	}
	s.agents.Started = map[string]StartedAgent{"dup": {At: time.Now(), ProjectID: beta.ID}}
	s.syncRoles()
	if r, _ := s.roles.get("dup"); r.Role != "lead" || r.Model != "lead-model" {
		t.Errorf("the book gave dup %+v, want its own project's record", r)
	}
}
