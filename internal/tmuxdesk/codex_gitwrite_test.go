package tmuxdesk

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func gitRepoWithWorktree(t *testing.T, base string) (repo, worktree, common string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo = filepath.Join(root, base, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "init", "-q")
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "first")
	worktree = filepath.Join(root, base, "wt")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "side", worktree)
	return repo, worktree, filepath.Join(repo, ".git")
}

func codexWords(t *testing.T, o StartOptions) []string {
	t.Helper()
	d, log := fakeDesk(t, false)
	d.CodexBin = d.ClaudeBin
	if _, err := d.Start(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	got := calls(t, log)
	call := got[len(got)-1]
	for i, w := range call {
		if w == d.CodexBin {
			return call[i+1:]
		}
	}
	t.Fatalf("no codex in %q", call)
	return nil
}

func profileWords(t *testing.T, got []string) ([]string, map[string]string) {
	t.Helper()
	for i := 0; i+1 < len(got); i++ {
		if got[i] == "-c" && strings.HasPrefix(got[i+1], "permissions.arbor_worktree.filesystem=") {
			var doc struct {
				Permissions map[string]struct {
					Filesystem map[string]string
				}
			}
			if _, err := toml.Decode(got[i+1], &doc); err != nil {
				t.Fatalf("filesystem value is not TOML: %v\n%s", err, got[i+1])
			}
			rest := append(append([]string{}, got[:i]...), got[i+2:]...)
			return rest, doc.Permissions["arbor_worktree"].Filesystem
		}
	}
	return got, nil
}

func wantFilesystem(gitDir, common string) map[string]string {
	return map[string]string{
		gitDir:                                    "write",
		filepath.Join(common, "objects"):          "write",
		filepath.Join(common, "refs"):             "write",
		filepath.Join(common, "logs"):             "write",
		filepath.Join(common, "packed-refs"):      "write",
		filepath.Join(common, "packed-refs.lock"): "write",
		filepath.Join(gitDir, "commondir"):        "read",
		filepath.Join(gitDir, "gitdir"):           "read",
		filepath.Join(gitDir, "config.worktree"):  "read",
	}
}

var profileHead = []string{"-c", `sandbox_mode="workspace-write"`, "-c", `default_permissions="arbor_worktree"`, "-c", `permissions.arbor_worktree.extends=":workspace"`}

func TestCodexWorktreeCommitsThroughItsOwnGitFolders(t *testing.T) {
	_, worktree, common := gitRepoWithWorktree(t, "p")
	gitDir := filepath.Join(common, "worktrees", "wt")
	resume := "019e0000-0000-7000-8000-000000000001"
	cases := []struct {
		name string
		opts StartOptions
		head []string
	}{
		{"start", StartOptions{Program: "codex", Name: "c1", Dir: worktree, Sandbox: "workspace-write"}, nil},
		{"model and effort", StartOptions{Program: "codex", Name: "c1", Dir: worktree, Model: "m", Effort: "low", Sandbox: "workspace-write"},
			[]string{"-m", "m", "-c", "model_reasoning_effort=low"}},
		{"resume", StartOptions{Program: "codex", Name: "c1", Dir: worktree, Sandbox: "workspace-write", Resume: resume},
			[]string{"resume", resume, "-C", worktree, "--no-daemon"}},
	}
	for _, c := range cases {
		got, fs := profileWords(t, codexWords(t, c.opts))
		want := append(append([]string{}, c.head...), profileHead...)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, want)
		}
		if !reflect.DeepEqual(fs, wantFilesystem(gitDir, common)) {
			t.Errorf("%s: filesystem\n got %v\nwant %v", c.name, fs, wantFilesystem(gitDir, common))
		}
	}
}

func TestCodexWorktreeForkKeepsInstructionLast(t *testing.T) {
	_, worktree, common := gitRepoWithWorktree(t, "p")
	from := "019e0000-0000-7000-8000-000000000001"
	got, fs := profileWords(t, codexWords(t, StartOptions{Program: "codex", Name: "c1", Dir: worktree, Sandbox: "workspace-write",
		Fork: &ForkOptions{From: from, Instruction: "go on"}}))
	want := append(append([]string{"fork", from, "-C", worktree, "--no-daemon"}, profileHead...), "go on")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if !reflect.DeepEqual(fs, wantFilesystem(filepath.Join(common, "worktrees", "wt"), common)) {
		t.Errorf("filesystem %v", fs)
	}
}

func TestCodexGitFoldersWithQuotesAndSpaces(t *testing.T) {
	_, worktree, common := gitRepoWithWorktree(t, `my "odd" \ folder`)
	got, fs := profileWords(t, codexWords(t, StartOptions{Program: "codex", Name: "c1", Dir: worktree, Sandbox: "workspace-write"}))
	if !reflect.DeepEqual(got, profileHead) {
		t.Errorf("got %q", got)
	}
	if !reflect.DeepEqual(fs, wantFilesystem(filepath.Join(common, "worktrees", "wt"), common)) {
		t.Errorf("filesystem %v", fs)
	}
}

func TestCodexGitFoldersOnlyForAWorktreeThatAsks(t *testing.T) {
	repo, worktree, _ := gitRepoWithWorktree(t, "p")
	cases := []struct {
		name string
		opts StartOptions
		want []string
	}{
		{"project folder", StartOptions{Program: "codex", Name: "c1", Dir: repo, Sandbox: "workspace-write"},
			[]string{"--sandbox", "workspace-write"}},
		{"skip", StartOptions{Program: "codex", Name: "c1", Dir: worktree, SkipPermissions: true},
			[]string{"--dangerously-bypass-approvals-and-sandbox"}},
		{"read-only", StartOptions{Program: "codex", Name: "c1", Dir: worktree, Sandbox: "read-only"},
			[]string{"--sandbox", "read-only"}},
		{"not a git folder", StartOptions{Program: "codex", Name: "c1", Dir: t.TempDir(), Sandbox: "workspace-write"},
			[]string{"--sandbox", "workspace-write"}},
	}
	for _, c := range cases {
		if got := codexWords(t, c.opts); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestCodexGitFoldersRefuseAControlCharacter(t *testing.T) {
	if _, ok := tomlString("/a\nb"); ok {
		t.Error("a newline was written into a TOML string")
	}
	if q, ok := tomlString(`/a "b" \c`); !ok || q != `"/a \"b\" \\c"` {
		t.Errorf("got %s %v", q, ok)
	}
}

func TestClaudeInWorktreeGetsNoCodexProfile(t *testing.T) {
	_, worktree, _ := gitRepoWithWorktree(t, "p")
	d, log := fakeDesk(t, false)
	if _, err := d.Start(context.Background(), StartOptions{Name: "c1", Dir: worktree}); err != nil {
		t.Fatal(err)
	}
	for _, call := range calls(t, log) {
		for _, w := range call {
			if strings.Contains(w, "arbor_worktree") {
				t.Fatalf("claude start got the codex profile: %q", call)
			}
		}
	}
}
