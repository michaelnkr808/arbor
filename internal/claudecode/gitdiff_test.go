package claudecode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests cover the exported git questions of gitdiff.go. The hardening
// itself (programs named in the repository config) is also covered for the
// shared runner by the Changes tests.

// reviewRepo makes a repo with main and a feature branch that adds a line.
func reviewRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	writeIn(t, repo, "f.txt", "one\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "first")
	gitIn(t, repo, "checkout", "-q", "-b", "feature")
	writeIn(t, repo, "f.txt", "one\nBUGGY two\n")
	gitIn(t, repo, "commit", "-q", "-am", "second")
	return repo
}

// marker writes a script that leaves a mark file when run.
func marker(t *testing.T) (program, mark string) {
	t.Helper()
	dir := t.TempDir()
	program, mark = filepath.Join(dir, "prog.sh"), filepath.Join(dir, "ran")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ntouch "+mark+"\ncat\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return program, mark
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestDiffIsTheCommittedChangeSinceBase(t *testing.T) {
	repo := reviewRepo(t)
	writeIn(t, repo, "f.txt", "uncommitted\n") // not part of base...HEAD
	text, truncated, err := Diff(t.Context(), repo, "main", 1<<20)
	if err != nil || truncated {
		t.Fatalf("truncated %v, err %v", truncated, err)
	}
	if !strings.Contains(text, "+BUGGY two") || strings.Contains(text, "uncommitted") {
		t.Errorf("diff = %q", text)
	}
}

func TestDiffKeepsTheFirstLimitBytesAndSaysSo(t *testing.T) {
	repo := reviewRepo(t)
	text, truncated, err := Diff(t.Context(), repo, "main", 20)
	if err != nil || !truncated || len(text) != 20 {
		t.Errorf("len %d, truncated %v, err %v", len(text), truncated, err)
	}
	if !strings.HasPrefix(text, "diff --git") {
		t.Errorf("the kept part is not the start: %q", text)
	}
}

func TestDiffRefusesOddBasesAndFolders(t *testing.T) {
	repo := reviewRepo(t)
	if _, _, err := Diff(t.Context(), repo, "--output=/tmp/x", 100); err == nil {
		t.Error("an option-like base was accepted")
	}
	if _, _, err := Diff(t.Context(), filepath.Join(repo, "nope"), "main", 100); err == nil {
		t.Error("a missing folder was accepted")
	}
}

func TestDiffRunsNoProgramsNamedByTheRepositoryConfig(t *testing.T) {
	repo := reviewRepo(t)
	ext, extMark := marker(t)
	textconv, textconvMark := marker(t)
	clean, cleanMark := marker(t)
	fsmonitor, fsMark := marker(t)
	gitIn(t, repo, "config", "diff.external", ext)
	gitIn(t, repo, "config", "diff.evil.textconv", textconv)
	gitIn(t, repo, "config", "filter.evil.clean", clean)
	gitIn(t, repo, "config", "core.fsmonitor", fsmonitor)
	writeIn(t, repo, ".gitattributes", "*.txt diff=evil filter=evil\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "attributes")
	for _, mark := range []string{extMark, textconvMark, cleanMark, fsMark} {
		_ = os.Remove(mark) // the setup's own git calls ran them
	}
	writeIn(t, repo, "f.txt", "dirty working copy\n")

	text, _, err := Diff(t.Context(), repo, "main", 1<<20)
	if err != nil || !strings.Contains(text, "+BUGGY two") {
		t.Fatalf("err %v, diff %q", err, text)
	}
	for name, mark := range map[string]string{"diff.external": extMark, "textconv": textconvMark, "filter": cleanMark, "fsmonitor": fsMark} {
		if exists(mark) {
			t.Errorf("git ran the %s program named in the repository config", name)
		}
	}
}

func TestDiffIgnoresGitEnvironmentVariables(t *testing.T) {
	repo := reviewRepo(t)
	other := reviewRepo(t)
	writeIn(t, other, "f.txt", "OTHER-REPO-CONTENT\n")
	gitIn(t, other, "commit", "-q", "-am", "other")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	text, _, err := Diff(t.Context(), repo, "main", 1<<20)
	if err != nil || !strings.Contains(text, "+BUGGY two") || strings.Contains(text, "OTHER-REPO-CONTENT") {
		t.Errorf("err %v, diff %q", err, text)
	}
}

func TestDefaultBasePrefersOriginHeadThenMainThenMaster(t *testing.T) {
	repo := reviewRepo(t)
	if got, err := DefaultBase(t.Context(), repo); err != nil || got != "main" {
		t.Errorf("got %q, %v; want main", got, err)
	}
	// A remote whose HEAD points at its own main wins, and is returned as the
	// branch it names, not as "origin/HEAD".
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "main")
	gitIn(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	if got, err := DefaultBase(t.Context(), repo); err != nil || got != "origin/main" {
		t.Errorf("got %q, %v; want origin/main", got, err)
	}
	gitIn(t, repo, "update-ref", "-d", "refs/remotes/origin/main")
	gitIn(t, repo, "symbolic-ref", "--delete", "refs/remotes/origin/HEAD")
	gitIn(t, repo, "branch", "-m", "main", "master")
	if got, err := DefaultBase(t.Context(), repo); err != nil || got != "master" {
		t.Errorf("got %q, %v; want master", got, err)
	}
	gitIn(t, repo, "branch", "-m", "master", "trunk")
	if _, err := DefaultBase(t.Context(), repo); err == nil {
		t.Error("a repository with no main or master gave a base")
	}
}

func TestCurrentBranchAndCommitsAhead(t *testing.T) {
	repo := reviewRepo(t)
	if got, err := CurrentBranch(t.Context(), repo); err != nil || got != "feature" {
		t.Errorf("branch %q, %v", got, err)
	}
	if n, err := CommitsAhead(t.Context(), repo, "main"); err != nil || n != 1 {
		t.Errorf("ahead %d, %v", n, err)
	}
	gitIn(t, repo, "checkout", "-q", "--detach")
	if _, err := CurrentBranch(t.Context(), repo); err == nil {
		t.Error("a detached HEAD gave a branch")
	}
	if _, err := CommitsAhead(t.Context(), repo, "-x"); err == nil {
		t.Error("an option-like base was accepted")
	}
}
