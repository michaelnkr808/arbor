package ui

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func TestTeamSaysWhatWaitsOnYourWordAtEveryWidth(t *testing.T) {
	f := teamManyFacts(2)
	var items []pipeline.Item
	for i, id := range []string{"a", "b", "c", "d"} {
		items = append(items, pipeline.Item{ID: id, ProjectID: "p1", PR: teamPR(21+i, "ready", "ready-"+id), Block: pipeline.YourWord})
	}
	f.Board.Blocks = []pipeline.BlockItems{{Block: pipeline.Block{ID: pipeline.YourWord}, Items: items}}
	for _, sz := range [][2]int{{40, 24}, {80, 24}, {100, 30}, {120, 40}, {220, 60}} {
		lines := stripAll(teamRender(t, f, pipeline.YouID, sz[0], sz[1]))
		s := strings.Join(lines, "\n")
		if strings.Contains(s, "nothing waits") {
			t.Errorf("%v says nothing waits:\n%s", sz, s)
		}
		if !strings.Contains(lines[0], "wait for your word") || sz[0] > 40 && !strings.Contains(lines[0], "idle") {
			t.Errorf("%v header: %q", sz, lines[0])
		}
		if sz[0] == 40 && strings.Count(s, "4 wait for your word") < 3 {
			t.Errorf("%v does not say it whole:\n%s", sz, s)
		}
		if strings.Contains(s, "for your…") || strings.Contains(s, "your wo…") {
			t.Errorf("%v cuts the words:\n%s", sz, s)
		}
		t.Log("\n" + s)
	}
}
