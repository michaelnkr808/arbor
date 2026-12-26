package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAStartedWorkerStandsBesideItsSpecialistOnThePipelinePage(t *testing.T) {
	var codex, opencode, basic programs.Kind
	for _, k := range programs.All() {
		switch {
		case k.IsCodex():
			codex = k
		case k.IsOpenCode():
			opencode = k
		case k.Limited():
			basic = k
		}
	}
	for _, pair := range []struct{ spec, worker programs.Kind }{{codex, codex}, {basic, opencode}} {
		t.Run(pair.worker.ID+" under "+pair.spec.ID, func(t *testing.T) {
			d := newQuietDesk(t)
			if err := d.m.ws.SetProjectLead(d.a.ID, "arbor-live-one"); err != nil {
				t.Fatal(err)
			}
			if err := d.m.ws.AddSpecialist(d.a.ID, "spec"); err != nil {
				t.Fatal(err)
			}
			if err := d.m.ws.AddWorker(d.a.ID, "w1", "spec"); err != nil {
				t.Fatal(err)
			}
			d.quietPoll(t, 0)
			in := d.m.agents.Inner()
			in.CodexPanes, in.OpenCodePanes, in.BasicPanes = nil, nil, nil
			for i, a := range []struct {
				name string
				k    programs.Kind
			}{{"spec", pair.spec}, {"w1", pair.worker}} {
				p := agentsview.CodexPane{Name: a.name, State: agentsview.CodexIdle, PaneID: "%9" + string(rune('0'+i)), Path: d.a.Path, Runtime: a.k.Runtime}
				p.ProjectID, p.ProjectName, p.Found = d.a.ID, d.a.Name, true
				switch {
				case a.k.IsOpenCode():
					in.OpenCodePanes = append(in.OpenCodePanes, p)
				case a.k.Limited():
					in.BasicPanes = append(in.BasicPanes, p)
				default:
					in.CodexPanes = append(in.CodexPanes, p)
				}
			}
			d.m.pipe.project = d.a.ID
			boards, facts := d.m.pipelineBoards()
			for _, b := range boards {
				if b.Project.ID != d.a.ID {
					continue
				}
				team := pipeline.BuildTeam(d.m.pipelineTeamFacts(b, facts))
				nodes := map[string]pipeline.TeamNode{}
				for _, n := range team.Nodes {
					nodes[n.Name] = n
				}
				spec, worker := nodes["spec"], nodes["w1"]
				if spec.ID == "" || worker.Owner != spec.ID {
					t.Fatalf("w1 is not beside spec: %+v", team.Nodes)
				}
				if spec.Program != pair.spec.ID || worker.Program != pair.worker.ID {
					t.Fatalf("programs %q and %q", spec.Program, worker.Program)
				}
				return
			}
			t.Fatal("no board")
		})
	}
}
