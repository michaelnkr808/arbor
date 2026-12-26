package pipeline

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func starterMember(key, role string, k programs.Kind, startedBy string) TeamMember {
	return TeamMember{Agent: Agent{Key: key, ProjectID: "p1", Name: key, Role: role, Program: k.ID, State: StateIdle}, StartedBy: startedBy}
}

func TestAWorkerStartedThroughArborStandsBesideItsStarterOnEveryProgram(t *testing.T) {
	for _, worker := range programs.All() {
		for _, spec := range programs.All() {
			s := starterMember("spec", "agent", spec, "")
			s.Specialist = true
			sub := starterMember("sub", "worker", spec, "")
			sub.Agent.LeadKey = "busy"
			inner := starterMember("inner", "worker", spec, "")
			inner.Agent.LeadKey = "spec"
			team := BuildTeam(TeamFacts{
				Board:       Board{Project: Project{ID: "p1", Name: "demo", Lead: "boss"}},
				Specialists: []string{"spec"},
				Members: []TeamMember{
					starterMember("boss", "lead", spec, ""), s, inner,
					starterMember("by-spec", "agent", worker, "spec"),
					starterMember("by-boss", "agent", worker, "boss"),
					starterMember("by-gone", "agent", worker, "gone"),
					starterMember("by-none", "agent", worker, ""),
					starterMember("busy", "agent", worker, "spec"), sub,
				},
			})
			want := map[string]struct {
				owner string
				kind  NodeKind
			}{
				"by-spec": {"spec", NodeWorker},
				"inner":   {"spec", NodeWorker},
				"by-boss": {"boss", NodeAgent},
				"by-gone": {"boss", NodeAgent},
				"by-none": {"boss", NodeAgent},
				"busy":    {"boss", NodeAgent},
				"sub":     {"busy", NodeWorker},
			}
			for id, w := range want {
				n, ok := team.Node(id)
				if !ok || n.Owner != w.owner || n.Kind != w.kind {
					t.Errorf("%s under %s: %s is %v owner %q kind %v, want owner %q kind %v", worker.Name, spec.Name, id, ok, n.Owner, n.Kind, w.owner, w.kind)
				}
			}
		}
	}
}
