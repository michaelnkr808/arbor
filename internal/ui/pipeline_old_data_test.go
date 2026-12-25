package ui

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func TestTeamTopLineKeepsTheOldDataWarning(t *testing.T) {
	for _, name := range []string{"demo", "a-much-longer-project-name"} {
		for _, word := range []int{0, 4} {
			f := teamManyFacts(2)
			f.Board.Project.Name = name
			f.Board.Flow = &pipeline.FlowInfo{Header: "GitHub 3h old", Stale: true}
			var items []pipeline.Item
			for i, id := range []string{"a", "b", "c", "d"}[:word] {
				items = append(items, pipeline.Item{ID: id, ProjectID: "p1", PR: teamPR(21+i, "ready", "ready-"+id), Block: pipeline.YourWord})
			}
			f.Board.Blocks = []pipeline.BlockItems{{Block: pipeline.Block{ID: pipeline.YourWord}, Items: items}}
			from := map[string]int{"demo": 87, "a-much-longer-project-name": 108}[name]
			for w := from; w <= 220; w++ {
				head := strings.TrimSpace(stripAll(teamRender(t, f, pipeline.YouID, w, 34))[0])
				if !strings.HasSuffix(head, "  GitHub 3h old") {
					t.Errorf("%s, %d columns, %d at your word: no old-data warning: %q", name, w, word, head)
				}
				if w >= 120 && strings.HasSuffix(strings.TrimSpace(strings.TrimSuffix(head, "GitHub 3h old")), " · d") {
					t.Errorf("%s, %d columns, %d at your word: a bare d: %q", name, w, word, head)
				}
			}
		}
	}
}
