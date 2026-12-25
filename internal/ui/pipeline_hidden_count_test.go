package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func mergedCountFacts(n int) pipeline.TeamFacts {
	var items []pipeline.Item
	for i := 0; i < n; i++ {
		pr := teamPR(400+i, fmt.Sprintf("Change number %d", i), fmt.Sprintf("branch-%d", i))
		pr.Pull = &pipeline.GHPull{Number: 400 + i, MergedAt: teamNow.Add(-time.Duration(i+1) * time.Minute)}
		items = append(items, pipeline.Item{ID: fmt.Sprintf("i-%d", 400+i), ProjectID: "p1", PR: pr, Block: pipeline.MergedToday})
	}
	b := pipeline.Board{Project: pipeline.Project{ID: "p1", Name: "arbor"}, Blocks: []pipeline.BlockItems{{Block: pipeline.Block{ID: pipeline.MergedToday, NoSelect: true}, Items: items}}}
	return pipeline.TeamFacts{Board: b, Looked: teamNow, Now: teamNow}
}

func TestMergedBoxCountsOnlyTheLinesItHides(t *testing.T) {
	cases := []struct {
		n    int
		more string
	}{{3, "+1 ┆"}, {12, "+10 ┆"}}
	for _, c := range cases {
		s := strings.Join(stripAll(teamRender(t, mergedCountFacts(c.n), "", 170, 26)), "\n")
		if !strings.Contains(s, "✓ #401 Change") || strings.Contains(s, "✓ #402 Change") {
			t.Errorf("%d merged items: the box does not show exactly two rows:\n%s", c.n, s)
		}
		if !strings.Contains(s, c.more) {
			t.Errorf("%d merged items: no %q in the box:\n%s", c.n, c.more, s)
		}
	}
	s := strings.Join(stripAll(teamRender(t, mergedCountFacts(2), "", 170, 26)), "\n")
	if !strings.Contains(s, "✓ #401 Change") {
		t.Errorf("two merged items: the second one is not shown:\n%s", s)
	}
	if strings.Contains(s, " +") {
		t.Errorf("two merged items fit, but the box says more:\n%s", s)
	}
}
