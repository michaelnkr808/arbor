package review

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests moved here with the code they cover: the pure helpers and the
// git half, run against small throwaway repositories.

// git runs a git command in dir or fails the test.
func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

// newReviewRepo makes a repository with a main branch and a feature branch
// that changes f.txt.
func newReviewRepo(t *testing.T) string {
	t.Helper()
	dir, err := workspace.CanonicalPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	writeFile(t, filepath.Join(dir, "f.txt"), "one\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "first")
	git(t, dir, "checkout", "-q", "-b", "feature")
	writeFile(t, filepath.Join(dir, "f.txt"), "one\nBUGGY two\n")
	git(t, dir, "commit", "-q", "-am", "second")
	return dir
}

func TestReviewRefusalWords(t *testing.T) {
	if got := Refusal(workspace.Role{Name: "X", Kind: workspace.RoleReview, Backend: "nowhere"}); !strings.Contains(got, "backend can't do this") {
		t.Errorf("a backend with no review ability: %q", got)
	}
	for _, backend := range []string{workspace.BackendCodex, workspace.BackendClaudeCode} {
		if got := Refusal(workspace.Role{Name: "X", Kind: workspace.RoleReview, Backend: backend}); got != "" {
			t.Errorf("%s was refused: %q", backend, got)
		}
	}
}

func TestBuildDiffIsCappedAndSaysSo(t *testing.T) {
	repo := newReviewRepo(t)
	big := strings.Repeat("x", 100) + "\n"
	writeFile(t, filepath.Join(repo, "big.txt"), strings.Repeat(big, 5000)) // about 505,000 characters
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "big")
	diff, truncated, err := BuildDiff(t.Context(), Target{Dir: repo, Branch: "feature", Base: "main"})
	if err != nil || !truncated {
		t.Fatalf("truncated %v, err %v", truncated, err)
	}
	if !strings.Contains(diff, "diff truncated") || !strings.HasSuffix(diff, DiffTruncatedNote) {
		t.Errorf("the cut is not marked: ...%q", diff[len(diff)-80:])
	}
	if cut := strings.TrimSuffix(diff, DiffTruncatedNote); len([]rune(cut)) != MaxDiffChars {
		t.Errorf("kept %d characters, want %d", len([]rune(cut)), MaxDiffChars)
	}
}

func TestBuildDiffUnderTheCapIsLeftAlone(t *testing.T) {
	repo := newReviewRepo(t)
	diff, truncated, err := BuildDiff(t.Context(), Target{Dir: repo, Branch: "feature", Base: "main"})
	if err != nil || truncated || strings.Contains(diff, "diff truncated") {
		t.Errorf("truncated %v, err %v, diff %q", truncated, err, diff)
	}
}

func TestBuildDiffRunsNoProgramsNamedByTheRepositoryConfig(t *testing.T) {
	repo := newReviewRepo(t)
	marks := t.TempDir()
	touch := func(name string) string { // a program that leaves a mark when run
		path := filepath.Join(marks, name+".sh")
		writeFile(t, path, "#!/bin/sh\ntouch "+filepath.Join(marks, name+".ran")+"\ncat\n")
		return path
	}
	ext := touch("ext")
	git(t, repo, "config", "diff.external", ext)
	git(t, repo, "config", "diff.evil.textconv", touch("textconv"))
	git(t, repo, "config", "filter.evil.clean", touch("clean"))
	git(t, repo, "config", "core.fsmonitor", touch("fsmonitor"))
	writeFile(t, filepath.Join(repo, ".gitattributes"), "*.txt diff=evil filter=evil\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "attributes")
	// The setup above ran git without the hardening, so those programs ran;
	// clear the marks and look only at what BuildDiff does.
	stale, _ := filepath.Glob(filepath.Join(marks, "*.ran"))
	for _, f := range stale {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(repo, "f.txt"), "dirty working copy\n") // makes git want to run the clean filter

	diff, _, err := BuildDiff(t.Context(), Target{Dir: repo, Branch: "feature", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "+BUGGY two") {
		t.Errorf("the diff is missing its content:\n%s", diff)
	}
	ran, _ := filepath.Glob(filepath.Join(marks, "*.ran"))
	if len(ran) != 0 {
		t.Errorf("programs from the repository config ran: %v", ran)
	}
}

func TestBuildDiffIgnoresGitEnvironmentVariables(t *testing.T) {
	repo := newReviewRepo(t)
	other := newReviewRepo(t)
	writeFile(t, filepath.Join(other, "f.txt"), "OTHER-REPO-CONTENT\n")
	git(t, other, "commit", "-q", "-am", "other")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git")) // would point git at the wrong repository
	diff, _, err := BuildDiff(t.Context(), Target{Dir: repo, Branch: "feature", Base: "main"})
	if err != nil || !strings.Contains(diff, "+BUGGY two") || strings.Contains(diff, "OTHER-REPO-CONTENT") {
		t.Errorf("err %v, diff %q", err, diff)
	}
}

func TestBaseIsFoundLikeChanges(t *testing.T) {
	repo := newReviewRepo(t)
	git(t, repo, "branch", "-m", "main", "master") // only master exists
	target, err := ResolveTarget(t.Context(), repo)
	if err != nil || target.Base != "master" {
		t.Errorf("target %+v, err %v", target, err)
	}
	git(t, repo, "branch", "-q", "stable", "master")
	git(t, repo, "branch", "-D", "master")
	if _, err := ResolveTarget(t.Context(), repo); err == nil || !strings.Contains(err.Error(), "no main or master") {
		t.Errorf("with no main or master: %v", err)
	}
}

func TestRepoFromURL(t *testing.T) {
	cases := map[string]string{
		"https://github.com/acme/widgets/pull/7": "acme/widgets",
		"https://ghe.corp/acme/widgets/pull/7":   "acme/widgets",
		"":                                       "",
		"https://github.com/acme":                "",
	}
	for in, want := range cases {
		if got := RepoFromURL(in); got != want {
			t.Errorf("RepoFromURL(%q) = %q, want %q", in, got, want)
		}
	}
}
