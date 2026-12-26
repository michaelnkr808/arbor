package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func starterRig(t *testing.T, of map[string]programs.Kind) (*State, workspace.Project) {
	t.Helper()
	s, _, alpha, _ := newState(t)
	ws := s.host.Workspace()
	if err := ws.SetProjectLead(alpha.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := ws.AddSpecialist(alpha.ID, "spec"); err != nil {
		t.Fatal(err)
	}
	for name, parent := range map[string]string{"by-spec": "spec", "by-boss": "boss", "by-gone": "gone"} {
		if err := ws.AddWorker(alpha.ID, name, parent); err != nil {
			t.Fatal(err)
		}
	}
	a := &s.agents
	var claude []claudecode.Session
	groups := map[string]workspace.Project{}
	for name, k := range of {
		if k.IsClaudeCode() {
			claude = append(claude, claudecode.Session{ID: "id-" + name, SessionID: "s-" + name, Name: name, Cwd: alpha.Path, Kind: fixtureKind, State: claudecode.StateIdle})
			groups["id-"+name] = alpha
			continue
		}
		pane := CodexPane{Name: name, Runtime: k.Runtime, State: CodexIdle, PaneID: "%" + name, Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true}
		switch {
		case k.IsCodex():
			a.CodexPanes = append(a.CodexPanes, pane)
		case k.IsOpenCode():
			a.OpenCodePanes = append(a.OpenCodePanes, pane)
		default:
			a.BasicPanes = append(a.BasicPanes, pane)
		}
	}
	place(s, groups, claude...)
	s.reloadProjectInMemory(alpha.ID)
	return s, alpha
}

func TestPipelineFactsNameTheStarterTheListNestsAWorkerUnderOnEveryProgram(t *testing.T) {
	for _, worker := range programs.All() {
		for _, spec := range programs.All() {
			s, _ := starterRig(t, map[string]programs.Kind{"boss": spec, "spec": spec, "by-spec": worker, "by-boss": worker, "by-gone": worker})
			_, agents := s.PipelineFacts()
			keys, started := map[string]string{}, map[string]string{}
			for _, a := range agents {
				keys[a.Row.TmuxName], started[a.Row.TmuxName] = a.Row.Key, a.StartedBy
			}
			if keys["spec"] == "" || keys["by-spec"] == "" {
				t.Fatalf("%s under %s: agents %v", worker.Name, spec.Name, keys)
			}
			want := map[string]string{"by-spec": keys["spec"], "by-boss": keys["boss"], "by-gone": "", "spec": "", "boss": ""}
			for name, key := range want {
				if started[name] != key {
					t.Errorf("%s under %s: %s started by %q, want %q", worker.Name, spec.Name, name, started[name], key)
				}
			}
		}
	}
}
