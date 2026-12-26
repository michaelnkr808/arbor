package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func ownFolder(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func commitIn(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "init")
}

func submodule(t *testing.T) string {
	base := ownFolder(t)
	lib, app := filepath.Join(base, "lib"), filepath.Join(base, "app")
	gitIn(t, base, "init", "-q", "-b", "main", lib)
	commitIn(t, lib)
	gitIn(t, base, "init", "-q", "-b", "main", app)
	commitIn(t, app)
	gitIn(t, app, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "sub")
	return filepath.Join(app, "sub")
}

func separateGitDir(t *testing.T) string {
	base := ownFolder(t)
	root := filepath.Join(base, "work")
	gitIn(t, base, "init", "-q", "-b", "main", "--separate-git-dir", filepath.Join(base, "store"), root)
	commitIn(t, root)
	return root
}

func rigAt(t *testing.T, repo string) *growthRig {
	t.Helper()
	g := &growthRig{ws: workspace.Open(t.TempDir()), repo: repo, wt: repo + "-side"}
	var err error
	if g.id, err = turnRepoID(repo); err != nil {
		t.Fatal(err)
	}
	g.e = newTurnEngine(g.ws, nil)
	return g
}

func (g *growthRig) turnIn(t *testing.T, dir string) {
	t.Helper()
	g.edge(workspace.TurnEdgeStart, "codex:"+dir, dir)
	g.write(t, dir, "changed "+dir+"\n")
	g.edge(workspace.TurnEdgeEnd, "codex:"+dir, dir)
	if len(g.turns(t, dir)) != 1 {
		t.Fatalf("turns of %s: %q", dir, describe(g.turns(t, dir)))
	}
}

func TestTheSweepKeepsTheTurnsOfALiveFolder(t *testing.T) {
	for name, build := range map[string]func(*testing.T) string{"submodule": submodule, "separate git dir": separateGitDir} {
		t.Run(name, func(t *testing.T) {
			g := rigAt(t, build(t))
			g.turnIn(t, g.repo)
			g.sweep()
			if len(g.turns(t, g.repo)) != 1 {
				t.Fatal("the sweep dropped the turns of a folder that is there")
			}
			gitIn(t, g.repo, "worktree", "add", "-q", "-b", "side", g.wt)
			g.turnIn(t, g.wt)
			if err := os.Rename(g.repo, g.repo+".away"); err != nil {
				t.Fatal(err)
			}
			g.sweep()
			if len(g.turns(t, g.repo)) != 1 || len(g.turns(t, g.wt)) != 1 {
				t.Error("the sweep dropped turns while the main work tree was away")
			}
		})
	}
}

func TestTheSweepIsNotMisledByAnotherRepositoryInARemovedFolder(t *testing.T) {
	g := newGrowthRig(t)
	other := filepath.Join(filepath.Dir(g.repo), "a-side")
	gitIn(t, g.repo, "worktree", "add", "-q", "-b", "second", other)
	g.turnIn(t, other)
	g.turnIn(t, g.repo)
	gitIn(t, g.repo, "worktree", "remove", "--force", other)
	gitIn(t, g.repo, "init", "-q", "-b", "main", other)
	commitIn(t, other)
	g.sweep()
	if len(g.turns(t, g.repo)) != 1 {
		t.Error("the live folder's turns went")
	}
	if len(g.turns(t, other)) != 0 {
		t.Error("the removed worktree's turns stayed")
	}
}

func TestTheSweepDropsARemovedWorktreeOfABareRepository(t *testing.T) {
	base := ownFolder(t)
	seed, bare := filepath.Join(base, "seed"), filepath.Join(base, "repo.git")
	gitIn(t, base, "init", "-q", "-b", "main", seed)
	commitIn(t, seed)
	gitIn(t, base, "clone", "-q", "--bare", seed, bare)
	one, two := filepath.Join(base, "one"), filepath.Join(base, "two")
	gitIn(t, bare, "worktree", "add", "-q", "-b", "one", one)
	gitIn(t, bare, "worktree", "add", "-q", "-b", "two", two)
	g := rigAt(t, one)
	g.turnIn(t, one)
	g.turnIn(t, two)
	gitIn(t, bare, "worktree", "remove", "--force", two)
	g.sweep()
	if len(g.turns(t, one)) != 1 || len(g.turns(t, two)) != 0 {
		t.Errorf("one %q, two %q", describe(g.turns(t, one)), describe(g.turns(t, two)))
	}
}

type slowTidyOps struct {
	gitTurnOps
	slow    string
	started chan struct{}
	finish  chan struct{}
}

type slowTidyStore struct {
	turnStore
	ops *slowTidyOps
}

func (s slowTidyStore) LooseObjects() int { return turnLooseMost }

func (s slowTidyStore) Tidy(ctx context.Context, bases []string) error {
	close(s.ops.started)
	<-s.ops.finish
	return s.turnStore.(turnTidier).Tidy(ctx, bases)
}

func (o *slowTidyOps) OpenStore(ctx context.Context, repoID, root string) (turnStore, error) {
	st, err := o.gitTurnOps.OpenStore(ctx, repoID, root)
	if err != nil || repoID != o.slow {
		return st, err
	}
	return slowTidyStore{turnStore: st, ops: o}, nil
}

func TestATidyHoldsUpOnlyItsOwnRepository(t *testing.T) {
	for _, by := range []string{"the sweep", "a turn's end"} {
		t.Run(by, func(t *testing.T) {
			g := newGrowthRig(t)
			g.edge(workspace.TurnEdgeStart, "codex:first", g.repo)
			g.write(t, g.repo, "first\n")
			g.edge(workspace.TurnEdgeEnd, "codex:first", g.repo)
			other := rigAt(t, separateGitDir(t))
			other.ws, other.e = g.ws, g.e
			ops := &slowTidyOps{gitTurnOps: g.e.gitOps().(gitTurnOps), slow: g.id, started: make(chan struct{}), finish: make(chan struct{})}
			g.e.prepMu.Lock()
			g.e.ops = ops
			delete(g.e.stores, g.id)
			g.e.prepMu.Unlock()
			g.edge(workspace.TurnEdgeStart, "codex:warm", other.repo)
			g.edge(workspace.TurnEdgeEnd, "codex:warm", other.repo)

			g.e.mu.Lock()
			g.e.lastGC = map[string]time.Time{}
			g.e.mu.Unlock()
			ended := make(chan struct{})
			go func() {
				defer close(ended)
				if by == "the sweep" {
					g.sweep()
					return
				}
				g.turnEndOnly(t)
			}()
			<-ops.started
			before := len(g.turns(t, g.repo))
			send := func(edge, key, dir string) {
				ed := turnEdge{Key: key, Name: key, Dir: dir, Edge: edge, At: time.Now()}
				if cmd := g.e.take(context.Background(), []turnSeen{{Key: key, Dir: dir}}, []turnEdge{ed}); cmd != nil {
					go cmd()
				}
			}
			for _, dir := range []string{g.repo, g.wt} {
				send(workspace.TurnEdgeStart, "grok:"+dir, dir)
				g.write(t, dir, "meanwhile\n")
				send(workspace.TurnEdgeEnd, "grok:"+dir, dir)
			}
			send(workspace.TurnEdgeStart, "muse:o", other.repo)
			waitFor(t, func() bool {
				g.e.mu.Lock()
				defer g.e.mu.Unlock()
				tree := g.e.trees[other.repo]
				return tree.job == nil && !tree.running
			})
			g.write(t, other.repo, "other\n")
			send(workspace.TurnEdgeEnd, "muse:o", other.repo)
			waitFor(t, func() bool { return len(other.turns(t, other.repo)) == 1 })
			if n := len(g.turns(t, g.repo)); n != before {
				t.Errorf("a snapshot was taken in the middle of the tidy: %d entries, had %d", n, before)
			}
			close(ops.finish)
			<-ended
			waitFor(t, func() bool { return len(g.turns(t, g.repo)) == before+1 && len(g.turns(t, g.wt)) == 1 })
			es := g.turns(t, g.repo)
			if last := es[len(es)-1]; last.Record == "" || last.Kind != workspace.TurnKindTurn {
				t.Errorf("the turn taken after the tidy: %q", describe(es))
			}
		})
	}
}

func (g *growthRig) turnEndOnly(t *testing.T) {
	g.edge(workspace.TurnEdgeStart, "codex:again", g.repo)
}
