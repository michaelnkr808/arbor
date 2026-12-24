package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAQuietBoxShowsOneTimeOnEveryProgram(t *testing.T) {
	for _, k := range programs.All() {
		for words, want := range map[string]string{"quiet 9m": "", "work": "8m"} {
			a := teamAgent("k-a", "solo", "agent", pipeline.StateWorking)
			a.Program, a.Words = k.ID, words
			f := pipeline.TeamFacts{
				Board:   pipeline.Board{Project: pipeline.Project{ID: "p1", Name: "webapp"}},
				Members: []pipeline.TeamMember{{Agent: a, Since: teamNow.Add(-8 * time.Minute)}},
				Now:     teamNow,
			}
			v := TeamView{Team: pipeline.BuildTeam(f), Now: teamNow, Status: pipeline.Status{Now: teamNow}}
			shown := "working"
			if want == "" {
				shown = words
			}
			for where, lines := range map[string][]string{"page": stripAll(RenderTeam(v, 170, 50)), "picture": TeamPicture(v, 170)} {
				row := ""
				for _, l := range lines[1:] {
					if strings.Contains(l, shown) {
						row = l
						break
					}
				}
				if row == "" || strings.Contains(row, "8m") != (want != "") {
					t.Errorf("%s, %s, %q: the box's row is %q", k.ID, where, words, row)
				}
			}
		}
	}
}
