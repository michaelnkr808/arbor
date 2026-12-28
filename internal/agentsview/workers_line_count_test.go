package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func workersLine(t *testing.T, s *State, parent string) Row {
	t.Helper()
	rows := s.agentRowsWith(true)
	for _, p := range rows {
		if !s.rowCalled(p, parent) {
			continue
		}
		for _, r := range rows {
			if r.WorkersGroup && r.LeadKey == p.Key && strings.Contains(r.Name, "Arbor worker") {
				return r
			}
		}
	}
	t.Fatalf("no workers line under %s", parent)
	return Row{}
}

func TestTheWorkersLineCountsAsTheTopDoesAndNotAPausedWorker(t *testing.T) {
	for _, k := range programs.All() {
		s, h, alpha, w := behindLine(t, k.ID)
		n, err := h.tree.AddAgentNode(tree.RootID, "napper", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.Kept, n.Paused, n.AgentRuntime = "old", true, true, k.Runtime
		project := s.agents.Projects[alpha.ID]
		parent, ok := project.WorkerParent(w.Name)
		if !ok {
			t.Fatalf("%s: %s is not a worker", k.ID, w.Name)
		}
		if err := h.ws.AddWorker(alpha.ID, "napper", parent); err != nil {
			t.Fatal(err)
		}
		s.reloadProjectInMemory(alpha.ID)

		line := workersLine(t, s, parent)
		if !strings.HasSuffix(line.Name, "Arbor workers") || !line.Dim {
			t.Errorf("%s, a paused worker and a quiet one: line %q, dim %v", k.ID, line.Name, line.Dim)
		}
		if rows := s.NeedsYouRows(); len(rows) != 0 {
			t.Errorf("%s: %d rows need you", k.ID, len(rows))
		}

		if k.ID == programs.IDClaudeCode {
			for i := range s.agents.Sessions {
				if s.agents.Sessions[i].ID == "w1" {
					s.agents.Sessions[i].State = claudecode.StateNeedsYou
				}
			}
		} else {
			markNeeds(s, w.Key)
		}
		line = workersLine(t, s, parent)
		if !strings.HasSuffix(line.Name, "Arbor workers · 1 needs you") || line.Dim {
			t.Errorf("%s, a paused worker and an asking one: line %q, dim %v", k.ID, line.Name, line.Dim)
		}
		if rows := s.NeedsYouRows(); len(rows) != 1 || rows[0].Key != w.Key {
			t.Errorf("%s: %d rows need you", k.ID, len(rows))
		}
	}
}
