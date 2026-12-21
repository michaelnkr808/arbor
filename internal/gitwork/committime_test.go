package gitwork

import (
	"path/filepath"
	"strconv"
	"testing"
)

// LastCommitTime reads the time of the commit a folder has checked out: the
// main work tree and a linked worktree each give their own, and nothing in
// the folder changes.
func TestLastCommitTimeReadsHEADAndWritesNothing(t *testing.T) {
	e := newEnv(t)
	wt := e.linkedWorktree(t, "wt1")
	write(t, filepath.Join(wt, "g.txt"), "g\n")
	rawGit(t, wt, "add", "-A")
	rawGit(t, wt, "commit", "-q", "-m", "later")
	want := rawGit(t, wt, "log", "-1", "--format=%ct")
	statusBefore := rawGit(t, wt, "status", "--porcelain")
	got, err := e.g.LastCommitTime(ctx, wt)
	if err != nil {
		t.Fatal(err)
	}
	if s := strconv.FormatInt(got.Unix(), 10); s != want {
		t.Errorf("commit time %s, want %s", s, want)
	}
	main, err := e.g.LastCommitTime(ctx, e.repo)
	if err != nil || main.IsZero() {
		t.Errorf("main work tree: %v, %v", main, err)
	}
	if rawGit(t, wt, "status", "--porcelain") != statusBefore {
		t.Error("reading the commit time changed the folder")
	}
	if _, err := e.g.LastCommitTime(ctx, "relative/path"); err == nil {
		t.Error("a relative folder must be refused")
	}
	if _, err := e.g.LastCommitTime(ctx, t.TempDir()); err == nil {
		t.Error("a folder that is not a repository must be an error")
	}
}
