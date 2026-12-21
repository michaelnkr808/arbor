package agentsview

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func headGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestHeadOfReadsTheCommitFromFiles(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	headGit(t, repo, "init", "-q", "-b", "main")
	headGit(t, repo, "commit", "-q", "--allow-empty", "-m", "one")
	headGit(t, repo, "worktree", "add", "-q", "-b", "arbor/one", filepath.Join(root, "wt"))
	headGit(t, filepath.Join(root, "wt"), "commit", "-q", "--allow-empty", "-m", "two")
	headGit(t, repo, "worktree", "add", "-q", "--detach", filepath.Join(root, "det"))
	for _, dir := range []string{repo, filepath.Join(root, "wt"), filepath.Join(root, "det")} {
		want := headGit(t, dir, "rev-parse", "HEAD")
		if got := HeadOf(dir); got != want {
			t.Errorf("%s: head %q, want %q", dir, got, want)
		}
	}
	headGit(t, repo, "pack-refs", "--all")
	if got, want := HeadOf(filepath.Join(root, "wt")), headGit(t, filepath.Join(root, "wt"), "rev-parse", "HEAD"); got != want {
		t.Errorf("after pack-refs: head %q, want %q", got, want)
	}
	for _, dir := range []string{root, "", "relative/path"} {
		if got := HeadOf(dir); got != "" {
			t.Errorf("%q: head %q outside a repository", dir, got)
		}
	}
}
