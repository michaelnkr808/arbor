package gitwork

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestADiffWritesNothingIntoThePersonsRepository(t *testing.T) {
	e := newTurnEnv(t)
	rawGit(t, e.repo, "gc", "-q")
	write(t, filepath.Join(e.repo, "empty.txt"), "")
	write(t, filepath.Join(e.repo, "new.txt"), "fresh\n")
	before := gitDirDigest(t, e.repo)
	res, err := e.g.DiffRepo(ctx, e.repo, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, "empty.txt") || !strings.Contains(res.Text, "+fresh") {
		t.Fatalf("the diff lost the new files:\n%s", res.Text)
	}
	stats, _, err := e.g.DiffStatRepo(ctx, e.repo)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, s := range stats {
		got[s.Path] = true
	}
	if !got["empty.txt"] || !got["new.txt"] {
		t.Fatalf("the stat lost the new files: %v", stats)
	}
	sameDigest(t, "a diff", before, gitDirDigest(t, e.repo))
}
