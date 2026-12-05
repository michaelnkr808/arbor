package gitwork

import (
	"path/filepath"
	"strings"
	"testing"
)

// linkedWorktree makes a linked worktree of the repo the way a user (or Claude
// Code) does, outside Arbor's home, on its own branch.
func (e *env) linkedWorktree(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(filepath.Dir(e.repo), name)
	rawGit(t, e.repo, "worktree", "add", "-q", "-b", "user/"+name, dir)
	return realPath(dir)
}

func TestRepoRootOfASubfolderAndOfALinkedWorktree(t *testing.T) {
	e := newEnv(t)
	write(t, filepath.Join(e.repo, "sub", "x.txt"), "x\n")
	rawGit(t, e.repo, "add", "-A")
	rawGit(t, e.repo, "commit", "-q", "-m", "sub")
	if got, err := e.g.RepoRoot(ctx, filepath.Join(e.repo, "sub")); err != nil || got != realPath(e.repo) {
		t.Fatalf("subfolder root = %q, %v; want the repo top %q", got, err, realPath(e.repo))
	}
	wt := e.linkedWorktree(t, "wt1")
	got, err := e.g.RepoRoot(ctx, wt)
	if err != nil || got != wt {
		t.Fatalf("a linked worktree's root = %q, %v; want its own top %q", got, err, wt)
	}
}

func TestSnapshotRepoOnALinkedWorktreeLeavesItUntouched(t *testing.T) {
	e := newEnv(t)
	wt := e.linkedWorktree(t, "wt1")
	write(t, filepath.Join(wt, "f.txt"), "a\nb\nc\nd\n")
	write(t, filepath.Join(wt, "new.txt"), "fresh\n")
	headBefore := rawGit(t, wt, "rev-parse", "HEAD")
	statusBefore := rawGit(t, wt, "status", "--porcelain")
	snap, err := e.g.SnapshotRepo(ctx, wt, "outside agent")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Clean || snap.Commit == headBefore {
		t.Fatalf("a dirty worktree must give a new commit, got %+v", snap)
	}
	if got := rawGit(t, e.repo, "show", snap.Commit+":new.txt"); got != "fresh" {
		t.Fatalf("snapshot lacks the untracked file: %q", got)
	}
	if got := rawGit(t, e.repo, "show", snap.Commit+":f.txt"); !strings.HasSuffix(got, "d") {
		t.Fatalf("snapshot lacks the uncommitted edit: %q", got)
	}
	if rawGit(t, wt, "rev-parse", "HEAD") != headBefore || rawGit(t, wt, "status", "--porcelain") != statusBefore {
		t.Fatal("the snapshot changed the linked worktree")
	}
	if got := rawGit(t, e.repo, "branch", "--list"); strings.Contains(got, "arbor/") {
		t.Fatalf("a snapshot must not make a branch: %q", got)
	}
}

func TestDiffRepoAgainstHEADIncludesNewFilesAndWritesNothing(t *testing.T) {
	e := newEnv(t)
	write(t, filepath.Join(e.repo, "f.txt"), "a\nb\nc\nd\n")
	write(t, filepath.Join(e.repo, "new.txt"), "fresh\n")
	statusBefore := rawGit(t, e.repo, "status", "--porcelain")
	stats, _, err := e.g.DiffStatRepo(ctx, e.repo)
	if err != nil || len(stats) != 2 {
		t.Fatalf("stats = %+v, %v; want f.txt and new.txt", stats, err)
	}
	res, err := e.g.DiffRepo(ctx, e.repo, 0)
	if err != nil || !strings.Contains(res.Text, "+d") || !strings.Contains(res.Text, "+fresh") {
		t.Fatalf("diff = %+v, %v", res, err)
	}
	if rawGit(t, e.repo, "status", "--porcelain") != statusBefore {
		t.Fatal("reading the diff changed the folder")
	}
	if _, err := e.g.DiffRepo(ctx, "relative/path", 0); err == nil {
		t.Fatal("a relative folder must be refused")
	}
}
