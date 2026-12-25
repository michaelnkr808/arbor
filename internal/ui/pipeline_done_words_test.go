package ui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func TestTeamTopLineKeepsDListsAllWholeFrom120Columns(t *testing.T) {
	for _, word := range []int{0, 4} {
		f := teamManyFacts(2)
		var items []pipeline.Item
		for i, id := range []string{"a", "b", "c", "d"}[:word] {
			items = append(items, pipeline.Item{ID: id, ProjectID: "p1", PR: teamPR(21+i, "ready", "ready-"+id), Block: pipeline.YourWord})
		}
		f.Board.Blocks = []pipeline.BlockItems{{Block: pipeline.Block{ID: pipeline.YourWord}, Items: items}}
		for w := 120; w <= 130; w++ {
			head := stripAll(teamRender(t, f, pipeline.YouID, w, 34))[0]
			if !strings.Contains(head, "done since you looked 22:50 · d lists all") && !strings.Contains(head, "done since you looked · d lists all") {
				t.Errorf("%d columns, %d at your word: %q", w, word, head)
			}
		}
	}
}

func TestTeamTopLineShowsOnlyWholePiecesAtEveryWidth(t *testing.T) {
	split := regexp.MustCompile(` {2,}`)
	whole := regexp.MustCompile(`^(lead arbor-head-2|◇ nothing waits on you|◇ (4 pull requests wait|4 wait) for your word|◆ \d+ needs you|● \d+ working|○ \d+ (idle|live)|GitHub read 2m ago|✓ (2|nothing) (done)?( today| since you looked( 22:50)?)?( · d( lists all)?)?)$`)
	for _, name := range []string{"demo", "a-much-longer-project-name"} {
		for _, word := range []int{0, 4} {
			f := teamManyFacts(2)
			f.Board.Project.Name = name
			f.Board.Flow = &pipeline.FlowInfo{Header: "GitHub read 2m ago"}
			var items []pipeline.Item
			for i, id := range []string{"a", "b", "c", "d"}[:word] {
				items = append(items, pipeline.Item{ID: id, ProjectID: "p1", PR: teamPR(21+i, "ready", "ready-"+id), Block: pipeline.YourWord})
			}
			f.Board.Blocks = []pipeline.BlockItems{{Block: pipeline.Block{ID: pipeline.YourWord}, Items: items}}
			for w := 60; w <= 160; w++ {
				head := strings.TrimSpace(stripAll(teamRender(t, f, pipeline.YouID, w, 34))[0])
				pieces := split.Split(head, -1)
				for _, p := range pieces[1:] {
					if !whole.MatchString(p) {
						t.Errorf("%s, %d columns, %d at your word: %q has the piece %q", name, w, word, head, p)
					}
				}
				if pieces[0] != name {
					t.Errorf("%d columns: %q", w, head)
				}
				if w >= 120 && !strings.Contains(head, "d lists all") {
					t.Errorf("%s, %d columns, %d at your word: no d lists all: %q", name, w, word, head)
				}
			}
		}
	}
}
