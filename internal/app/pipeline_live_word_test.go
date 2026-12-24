package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestAnAgentTheListCallsLiveIsLiveAndUnlitOnThePipelineOnEveryProgram(t *testing.T) {
	d := newQuietDesk(t)
	d.quietPoll(t, 0)
	m := d.m
	in := m.agents.Inner()
	in.CodexPanes, in.OpenCodePanes, in.BasicPanes = nil, nil, nil
	type look struct {
		list, page string
		busy       bool
	}
	want := map[string]look{"arbor-live-one": {"work", "working", true}}
	for i, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		p := agentsview.CodexPane{Name: "pane-" + k.ID, State: agentsview.CodexStarting, PaneID: "%9" + string(rune('0'+i)), Path: d.a.Path, Runtime: k.Runtime, Created: d.now}
		p.ProjectID, p.ProjectName, p.Found = d.a.ID, d.a.Name, true
		want[p.Name] = look{"live", "live", false}
		switch {
		case k.IsOpenCode():
			in.OpenCodePanes = append(in.OpenCodePanes, p)
		case k.Limited():
			in.BasicPanes = append(in.BasicPanes, p)
		default:
			in.CodexPanes = append(in.CodexPanes, p)
			want[p.Name] = look{"work", "working", true}
		}
	}
	got := map[string]look{}
	for _, r := range m.agents.AgentRows() {
		word, class := oneStateOf(r)
		got[r.Name] = look{list: oneTrueState(r, ui.OneRow{State: word, Class: class}).State}
	}
	m.pipe.project = d.a.ID
	boards, facts := m.pipelineBoards()
	for _, b := range boards {
		team := pipeline.BuildTeam(m.pipelineTeamFacts(b, facts))
		lit := map[string]bool{}
		for _, l := range pipeline.WatchFrom(b.Project.ID, d.now).Lights(team, d.now) {
			lit[l.Route[len(l.Route)-1]] = true
		}
		for _, n := range team.Nodes {
			if l, ok := got[n.Name]; ok {
				l.page, l.busy = n.Words, lit[n.ID]
				got[n.Name] = l
			}
		}
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s: %+v, want %+v", name, got[name], w)
		}
	}
}
