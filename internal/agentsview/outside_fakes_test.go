package agentsview

import (
	"context"

	"github.com/michaelnkr808/arbor/internal/gitwork"
)

// The parts of the stand-ins that the outside agents need.

func (g *fakeGit) RepoRoot(_ context.Context, dir string) (string, error) {
	g.calls = append(g.calls, "root:"+dir)
	if g.rootErr != nil {
		return "", g.rootErr
	}
	if g.root != "" {
		return g.root, nil
	}
	return dir, nil
}

func (g *fakeDiffGit) DiffRepo(_ context.Context, dir string, _ int) (*gitwork.DiffResult, error) {
	g.calls = append(g.calls, "diffrepo "+dir)
	return &gitwork.DiffResult{Text: "+against HEAD of " + dir + "\n", Truncated: g.cut}, g.err
}

func (g *fakeDiffGit) DiffStatRepo(_ context.Context, dir string) ([]gitwork.FileStat, bool, error) {
	g.calls = append(g.calls, "statrepo "+dir)
	return []gitwork.FileStat{{Path: "b.go", Added: 3, Deleted: 0}}, false, g.err
}
