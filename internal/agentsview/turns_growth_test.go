package agentsview

import (
	"context"
	"crypto/sha1"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type growthRig struct {
	ws       *workspace.Workspace
	e        *turnEngine
	id       string
	repo, wt string
}

func newGrowthRig(t *testing.T) *growthRig {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := &growthRig{ws: workspace.Open(t.TempDir()), repo: filepath.Join(base, "repo"), wt: filepath.Join(base, "wt")}
	if err := os.Mkdir(g.repo, 0o700); err != nil {
		t.Fatal(err)
	}
	gitIn(t, g.repo, "init", "-q", "-b", "main")
	g.write(t, g.repo, "one\n")
	gitIn(t, g.repo, "add", "-A")
	gitIn(t, g.repo, "commit", "-q", "-m", "init")
	gitIn(t, g.repo, "worktree", "add", "-q", "-b", "side", g.wt)
	if g.id, err = turnRepoID(g.repo); err != nil {
		t.Fatal(err)
	}
	g.e = newTurnEngine(g.ws, nil)
	return g
}

func (g *growthRig) write(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (g *growthRig) edge(edge, key, dir string) {
	ed := turnEdge{Key: key, Name: key, Dir: dir, Edge: edge, At: time.Now()}
	if cmd := g.e.take(context.Background(), []turnSeen{{Key: key, Dir: dir}}, []turnEdge{ed}); cmd != nil {
		cmd()
	}
}

func (g *growthRig) sweep() {
	g.e.mu.Lock()
	g.e.lastSweep = time.Time{}
	g.e.mu.Unlock()
	if cmd := g.e.take(context.Background(), nil, nil); cmd != nil {
		cmd()
	}
}

func (g *growthRig) turns(t *testing.T, root string) []workspace.TurnEntry {
	t.Helper()
	tl, err := g.ws.ReadTimeline(g.id)
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range tl.Trees {
		if tr.Root == root {
			return tr.Turns
		}
	}
	return nil
}

func (g *growthRig) has(t *testing.T, record string) bool {
	t.Helper()
	store := filepath.Join(g.ws.TurnsDir(), g.id+".git")
	all := gitIn(t, g.ws.TurnsDir(), "--git-dir", store, "cat-file", "--batch-all-objects", "--batch-check=%(objectname)")
	return strings.Contains(all, record)
}

func (g *growthRig) rewriteTimes(t *testing.T, at time.Time) {
	t.Helper()
	path := g.ws.TimelinePath(g.id)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "\"at\": ") {
			lines[i] = "\"at\": \"" + at.UTC().Format(time.RFC3339) + "\","
		}
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (g *growthRig) ageStore(t *testing.T) {
	t.Helper()
	old := time.Now().Add(-2 * time.Hour)
	err := filepath.WalkDir(filepath.Join(g.ws.TurnsDir(), g.id+".git", "objects"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return os.Chtimes(p, old, old)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTurnsDroppedWhileAnotherAgentWorksLeaveTheDisk(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			g := newGrowthRig(t)
			busy, other := k.RowKey("busy"), k.RowKey("other")
			g.edge(workspace.TurnEdgeStart, other, g.wt)
			g.write(t, g.wt, "old turn\n")
			g.edge(workspace.TurnEdgeEnd, other, g.wt)
			old := g.turns(t, g.wt)
			if len(old) != 1 || old[0].Record == "" {
				t.Fatalf("the old turn: %q", describe(old))
			}
			g.write(t, g.repo, "uncommitted before\n")
			g.edge(workspace.TurnEdgeStart, busy, g.repo)
			g.rewriteTimes(t, time.Now().Add(-workspace.TurnsKeepAge-time.Hour))
			g.ageStore(t)
			g.edge(workspace.TurnEdgeStart, other, g.wt)
			g.write(t, g.wt, "new turn\n")
			g.edge(workspace.TurnEdgeEnd, other, g.wt)
			if es := g.turns(t, g.wt); len(es) != 1 || es[0].Seq != 2 {
				t.Fatalf("after 30 days: %q", describe(es))
			}
			if g.has(t, old[0].Record) {
				t.Error("the dropped turn still takes disk, because another agent of the repository was working")
			}
			g.write(t, g.repo, "after\n")
			g.edge(workspace.TurnEdgeEnd, busy, g.repo)
			es := g.turns(t, g.repo)
			if len(es) != 1 || es[0].Record == "" {
				t.Fatalf("the busy agent's turn lost its start: %q", describe(es))
			}
			d, err := g.e.stores[g.id].(*gitwork.TurnStore).DiffTurn(context.Background(), es[0].Record, 0)
			if err != nil || !strings.Contains(d.Text, "-uncommitted before") || !strings.Contains(d.Text, "+after") {
				t.Errorf("the busy agent's diff: %v %+v", err, d)
			}
		})
	}
}

func TestTurnsOfARemovedWorktreeLeaveTheDisk(t *testing.T) {
	g := newGrowthRig(t)
	g.edge(workspace.TurnEdgeStart, "codex:a", g.wt)
	g.write(t, g.wt, "two\n")
	g.edge(workspace.TurnEdgeEnd, "codex:a", g.wt)
	es := g.turns(t, g.wt)
	if len(es) != 1 {
		t.Fatalf("turns %q", describe(es))
	}
	g.edge(workspace.TurnEdgeStart, "grok:b", g.repo)
	gitIn(t, g.repo, "worktree", "remove", "--force", g.wt)
	g.ageStore(t)
	g.sweep()
	if left := g.turns(t, g.wt); len(left) != 0 {
		t.Fatalf("the removed worktree keeps %q", describe(left))
	}
	if g.has(t, es[0].Record) {
		t.Error("the removed worktree's turn still takes disk")
	}
}

func TestLooseLeftoversOfTheStoreAreTidied(t *testing.T) {
	g := newGrowthRig(t)
	g.edge(workspace.TurnEdgeStart, "codex:a", g.wt)
	g.write(t, g.wt, "two\n")
	g.edge(workspace.TurnEdgeEnd, "codex:a", g.wt)
	store := filepath.Join(g.ws.TurnsDir(), g.id+".git")
	folder := filepath.Join(store, "objects", "17")
	src := filepath.Join(t.TempDir(), "blob")
	count := func() int {
		files, _ := os.ReadDir(folder)
		return len(files)
	}
	for i := 0; count() < 9; i++ {
		text := fmt.Sprintf("leftover %d", i)
		if sum := sha1.Sum(fmt.Appendf(nil, "blob %d\x00%s", len(text), text)); sum[0] != 0x17 {
			continue
		}
		if err := os.WriteFile(src, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		gitIn(t, store, "--git-dir", store, "hash-object", "-w", src)
	}
	g.ageStore(t)
	g.sweep()
	if n := count(); n != 0 {
		t.Errorf("%d leftovers no turn needs are still loose", n)
	}
	if !g.has(t, g.turns(t, g.wt)[0].Record) {
		t.Error("the kept turn went with the leftovers")
	}
}
