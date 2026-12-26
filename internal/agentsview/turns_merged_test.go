package agentsview

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestTurnsMergedWhileASnapshotWaitsAreNeverOneAgentsOnly(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			g := newGrowthRig(t)
			key := k.RowKey("one")
			g.edge(workspace.TurnEdgeStart, key, g.repo)
			g.write(t, g.repo, "turn one\n")
			rl := g.e.repoLock(g.id)
			rl.Lock()
			done := make(chan struct{})
			go func() {
				defer close(done)
				g.edge(workspace.TurnEdgeEnd, key, g.repo)
			}()
			waitFor(t, func() bool {
				g.e.mu.Lock()
				defer g.e.mu.Unlock()
				return g.e.trees[g.repo].running
			})
			g.write(t, g.repo, "a person's edit\n")
			for _, edge := range []string{workspace.TurnEdgeStart, workspace.TurnEdgeEnd} {
				g.write(t, g.repo, "turn two "+edge+"\n")
				ed := turnEdge{Key: key, Name: key, Dir: g.repo, Edge: edge, At: time.Now()}
				if cmd := g.e.take(context.Background(), []turnSeen{{Key: key, Dir: g.repo}}, []turnEdge{ed}); cmd != nil {
					t.Error("a second pump started")
				}
			}
			rl.Unlock()
			<-done
			es := g.turns(t, g.repo)
			if len(es) != 1 || es[0].Attribution != workspace.TurnUnclear || !slices.Contains(es[0].Notes, turnNoteFoldedGap) {
				t.Errorf("the merged entry: %q", describe(es))
			}
		})
	}
}
