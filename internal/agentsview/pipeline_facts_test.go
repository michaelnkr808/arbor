package agentsview

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// branchGit runs git in dir with no user or system config, for the test only.
func branchGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// BranchOf tells a worktree's branch, the main work tree (no branch of its
// own) and a worktree on a detached HEAD apart, from file reads only.
func TestBranchOfTellsTheThreeCasesApart(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	branchGit(t, repo, "init", "-q", "-b", "main")
	branchGit(t, repo, "commit", "-q", "--allow-empty", "-m", "one")
	branchGit(t, repo, "worktree", "add", "-q", "-b", "arbor/one", filepath.Join(root, "wt"))
	branchGit(t, repo, "worktree", "add", "-q", "--detach", filepath.Join(root, "det"))
	real := func(p string) string { r, _ := filepath.EvalSymlinks(p); return r }
	for _, c := range []struct {
		dir, branch, top string
		detached         bool
	}{
		{repo, "", repo, false},
		{filepath.Join(root, "wt"), "arbor/one", filepath.Join(root, "wt"), false},
		{filepath.Join(root, "det"), "", filepath.Join(root, "det"), true},
		{root, "", "", false},
	} {
		b, top, detached := BranchOf(c.dir)
		if b != c.branch || detached != c.detached || real(top) != real(c.top) {
			t.Errorf("%s: branch %q top %q detached %v, want %q %q %v", c.dir, b, top, detached, c.branch, c.top, c.detached)
		}
	}
}
