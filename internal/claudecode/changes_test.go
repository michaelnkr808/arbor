package claudecode

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// gitIn runs plain git in dir for test setup.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeIn(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newWorktree makes a repo on main with two files, then a worktree on a new
// branch with one committed change, one uncommitted change, one deletion and
// one untracked file.
func newWorktree(t *testing.T) (repo, tree string) {
	t.Helper()
	repo = t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	writeIn(t, repo, "keep.txt", "keep\n")
	writeIn(t, repo, "edit.txt", "one\n")
	writeIn(t, repo, "gone.txt", "bye\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "base")

	tree = filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "worktree-x", tree)
	writeIn(t, tree, "committed.txt", "new\n")
	gitIn(t, tree, "add", ".")
	gitIn(t, tree, "commit", "-q", "-m", "work")
	writeIn(t, tree, "edit.txt", "two\n")
	if err := os.Remove(filepath.Join(tree, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	writeIn(t, tree, "fresh.txt", "untracked\n")
	return repo, tree
}

func summarize(changes []Change) []string {
	var out []string
	for _, c := range changes {
		out = append(out, string(c.Status)+" "+c.Path)
	}
	sort.Strings(out)
	return out
}

func TestChangesAgainstMain(t *testing.T) {
	_, tree := newWorktree(t)
	got, err := Changes(bg, tree, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"added committed.txt", "deleted gone.txt", "modified edit.txt", "untracked fresh.txt"}
	if !reflect.DeepEqual(summarize(got), want) {
		t.Errorf("changes = %v, want %v", summarize(got), want)
	}
}

func TestChangesWithoutAnyBaseUsesHead(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "trunk") // no main, master or origin
	writeIn(t, repo, "a.txt", "a\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "base")
	writeIn(t, repo, "a.txt", "b\n")
	got, err := Changes(bg, repo, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"modified a.txt"}; !reflect.DeepEqual(summarize(got), want) {
		t.Errorf("changes = %v", summarize(got))
	}
}

func TestChangesRefusals(t *testing.T) {
	_, tree := newWorktree(t)
	if _, err := Changes(bg, "relative/path", ""); err == nil {
		t.Error("relative path should be refused")
	}
	if _, err := Changes(bg, filepath.Join(tree, "missing"), ""); err == nil {
		t.Error("missing folder should be refused")
	}
	if _, err := Changes(bg, tree, "--output=/tmp/x"); err == nil {
		t.Error("flag-like base should be refused")
	}
	if _, err := Changes(bg, tree, "no-such-branch"); err == nil {
		t.Error("unknown base should be an error")
	}
}

func TestChangesDoesNotRunConfiguredPrograms(t *testing.T) {
	repo, tree := newWorktree(t)
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "evil.sh")
	writeIn(t, filepath.Dir(script), "evil.sh", "#!/bin/sh\ntouch "+marker+"\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	// Config in the repository that would run a program if git trusted it.
	gitIn(t, repo, "config", "core.fsmonitor", script)
	gitIn(t, repo, "config", "diff.external", script)
	writeIn(t, tree, "edit.txt", "three\n")

	if _, err := Changes(bg, tree, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a program named in the repository's config was run")
	}
}

func TestChangesDoesNotRunFilterPrograms(t *testing.T) {
	repo, tree := newWorktree(t)
	marker := filepath.Join(t.TempDir(), "filter-ran")
	scriptDir := t.TempDir()
	writeIn(t, scriptDir, "filter.sh", "#!/bin/sh\ntouch "+marker+"\ncat\n")
	script := filepath.Join(scriptDir, "filter.sh")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "config", "filter.evil.clean", script)
	gitIn(t, repo, "config", "filter.evil.smudge", script)
	gitIn(t, repo, "config", "filter.evil.required", "true")
	writeIn(t, tree, ".gitattributes", "*.txt filter=evil\n")
	writeIn(t, tree, "edit.txt", "four\n")

	// Control: plain git really does run the program here, so the test can fail.
	gitIn(t, tree, "diff", "--name-status")
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("test setup is too weak: plain git did not run the filter")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}

	if _, err := Changes(bg, tree, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a filter program named in the repository's config was run")
	}
}

func TestFilterNames(t *testing.T) {
	cases := map[string]string{
		"filter.lfs.clean":  "lfs",
		"filter.a.b.smudge": "a.b",
		"filter.x.process":  "x",
		"filter.broken":     "",
		"core.fsmonitor":    "",
	}
	for key, want := range cases {
		got, ok := filterName(key)
		if got != want || ok != (want != "") {
			t.Errorf("filterName(%q) = %q, %v", key, got, ok)
		}
	}
}

func TestChangesUsesBranchStartNotMain(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	writeIn(t, repo, "base.txt", "base\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "base")
	// The main checkout is on a feature branch with its own work.
	gitIn(t, repo, "checkout", "-q", "-b", "feature")
	writeIn(t, repo, "feature.txt", "feature work\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "feature")
	// The session's worktree branches from the feature branch.
	tree := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "worktree-y", tree)
	writeIn(t, tree, "session.txt", "mine\n")
	gitIn(t, tree, "add", ".")
	gitIn(t, tree, "commit", "-q", "-m", "session work")

	got, err := Changes(bg, tree, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"added session.txt"}; !reflect.DeepEqual(summarize(got), want) {
		t.Errorf("changes = %v, want only the session's own work %v", summarize(got), want)
	}
	// Asking for main explicitly still works and shows both.
	both, err := Changes(bg, tree, "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(both) != 2 {
		t.Errorf("against main: %v", summarize(both))
	}
}

func TestChangesIgnoresGitEnvironment(t *testing.T) {
	_, tree := newWorktree(t)
	t.Setenv("GIT_DIR", t.TempDir()) // would point git at an empty folder
	t.Setenv("GIT_WORK_TREE", t.TempDir())
	got, err := Changes(bg, tree, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Errorf("changes = %v", summarize(got))
	}
}

func TestChangesCleansOddFileNames(t *testing.T) {
	_, tree := newWorktree(t)
	writeIn(t, tree, "bad\x1b[31mname.txt", "x")
	got, err := Changes(bg, tree, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range got {
		for _, r := range c.Path {
			if r < 0x20 {
				t.Errorf("control character in %q", c.Path)
			}
		}
	}
}

func TestGitEnvDropsAIKeysAndGitVars(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-secret")
	t.Setenv("CODEX_API_KEY", "sk-secret2")
	t.Setenv("GIT_DIR", "/nowhere")
	env := gitEnv()
	var path, home bool
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if slices.Contains(keys.StrippedEnv(), name) || strings.HasPrefix(strings.ToUpper(name), "GIT_") {
			t.Errorf("gitEnv still has %s", name)
		}
		path = path || name == "PATH"
		home = home || name == "HOME"
	}
	if !path || !home {
		t.Errorf("PATH/HOME missing: path=%v home=%v", path, home)
	}
}
