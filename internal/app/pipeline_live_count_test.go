package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestThePipelineCountsALiveAgentAsLiveNotIdleOnEveryProgram(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			d := newQuietDesk(t)
			d.quietPoll(t, 0)
			m := d.m
			in := m.agents.Inner()
			in.CodexPanes, in.OpenCodePanes, in.BasicPanes = nil, nil, nil
			pane := func(name, id string, state agentsview.CodexState) agentsview.CodexPane {
				p := agentsview.CodexPane{Name: name, State: state, PaneID: id, Path: d.a.Path, Runtime: k.Runtime, Created: d.now}
				p.ProjectID, p.ProjectName, p.Found = d.a.ID, d.a.Name, true
				return p
			}
			panes := []agentsview.CodexPane{pane("unread", "%91", agentsview.CodexStarting), pane("rester", "%92", agentsview.CodexIdle)}
			live, idle := 1, 1
			switch {
			case k.IsClaudeCode():
				live, idle = 0, 0
			case k.IsOpenCode():
				in.OpenCodePanes = panes
			case k.Limited():
				in.BasicPanes = panes
			default:
				in.CodexPanes = panes
				live = 0
			}
			working := 0
			for _, r := range m.agents.AgentRows() {
				if _, class := oneStateOf(r); r.ProjectID == d.a.ID && class == ui.OneWorking {
					working++
					t.Logf("%s works", r.Name)
				}
			}
			if working == 0 {
				t.Fatal("nobody works on this desk")
			}
			m.pipe.project = d.a.ID
			boards, facts := m.pipelineBoards()
			found := false
			for _, b := range boards {
				if b.Project.ID != d.a.ID {
					continue
				}
				found = true
				team := pipeline.BuildTeam(m.pipelineTeamFacts(b, facts))
				if team.Working != working || team.Live != live || team.Idle != idle {
					t.Errorf("%d working, %d live, %d idle; want %d, %d, %d", team.Working, team.Live, team.Idle, working, live, idle)
				}
				v := ui.TeamView{Team: team, Now: d.now}
				for where, lines := range map[string][]string{
					"diagram": ui.RenderTeam(v, 170, 50),
					"outline": ui.RenderTeam(v, 80, 24),
					"picture": ui.TeamPicture(v, 170),
				} {
					text := ansi.Strip(strings.Join(lines, "\n"))
					top := strings.SplitN(text, "\n", 2)[0]
					if strings.Contains(top, "○ 1 live") != (live == 1) {
						t.Errorf("%s: the top line is %q, want %d live", where, top, live)
					}
				}
				for _, l := range ui.RenderTeam(v, 80, 24) {
					l = ansi.Strip(l)
					if strings.Contains(l, "unread") && strings.Contains(l, "  live") != (live == 1) {
						t.Errorf("the outline's row is %q, want live %v", l, live == 1)
					}
					if strings.Contains(l, "rester") && strings.Contains(l, "  live") {
						t.Errorf("the outline calls an idle agent live: %q", l)
					}
				}
			}
			if !found {
				t.Fatal("the project has no diagram")
			}
		})
	}
}
