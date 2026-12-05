package gitwork

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The project folder may be a subfolder of a bigger repository.
func TestMergeIgnoredFileCheckWorksFromASubfolder(t *testing.T) {
	e := newEnv(t)
	sub := filepath.Join(e.repo, "sub")
	write(t, filepath.Join(sub, "keep.txt"), "k\n")
	rawGit(t, e.repo, "add", "-A")
	rawGit(t, e.repo, "commit", "-q", "-m", "sub")
	child := e.agent(t, "child")
	write(t, filepath.Join(child, "sub", "app.log"), "from child\n")
	rawGit(t, child, "add", "-f", "sub/app.log")
	rawGit(t, child, "commit", "-q", "-m", "track it")
	mine := filepath.Join(sub, "app.log")
	write(t, mine, "mine\n")
	_, err := e.g.MergeInto(ctx, sub, rawGit(t, sub, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "m")
	if !errors.Is(err, ErrIgnoredInTheWay) || !strings.Contains(err.Error(), "sub/app.log") {
		t.Fatalf("err = %v, want ErrIgnoredInTheWay naming sub/app.log", err)
	}
	if readFile(t, mine) != "mine\n" {
		t.Fatal("the file was overwritten")
	}
}

// Editing a tracked file in a subfolder project must merge fine.
func TestMergeEditingTrackedFileInSubfolderProject(t *testing.T) {
	e := newEnv(t)
	sub := filepath.Join(e.repo, "sub")
	write(t, filepath.Join(sub, "tracked.txt"), "one\n")
	rawGit(t, e.repo, "add", "-A")
	rawGit(t, e.repo, "commit", "-q", "-m", "sub")
	child := e.agent(t, "child")
	commitIn(t, child, "sub/tracked.txt", "two\n")
	if _, err := e.g.MergeInto(ctx, sub, rawGit(t, sub, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "m"); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(sub, "tracked.txt")) != "two\n" {
		t.Fatal("edit not merged")
	}
}

// On a case-insensitive disk, Local.log would replace local.log.
func TestMergeIgnoredFileCheckSeesCaseDifferences(t *testing.T) {
	e := newEnv(t)
	probe := filepath.Join(e.repo, "CaseProbe")
	write(t, probe, "x")
	if _, err := os.Lstat(filepath.Join(e.repo, "caseprobe")); err != nil {
		t.Skip("the temp filesystem is case-sensitive")
	}
	_ = os.Remove(probe)
	child := e.agent(t, "child")
	write(t, filepath.Join(child, "Local.log"), "from child\n")
	rawGit(t, child, "add", "-f", "Local.log")
	rawGit(t, child, "commit", "-q", "-m", "track it")
	mine := filepath.Join(e.repo, "local.log")
	write(t, mine, "mine\n")
	_, err := e.g.MergeInto(ctx, e.repo, rawGit(t, e.repo, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "m")
	if !errors.Is(err, ErrIgnoredInTheWay) {
		t.Fatalf("err = %v, want ErrIgnoredInTheWay", err)
	}
	if readFile(t, mine) != "mine\n" {
		t.Fatal("the file was overwritten")
	}
}

// A big ignored folder must not stop every fold.
func TestMergeWithManyIgnoredFilesIsFine(t *testing.T) {
	e := newEnv(t)
	child := e.agent(t, "child")
	commitIn(t, child, "c.txt", "c\n")
	for i := 0; i < 300; i++ {
		write(t, filepath.Join(e.repo, "ignored", "d", strings.Repeat("x", 30)+string(rune('a'+i%26)), string(rune('a'+i/26))+".txt"), "x")
	}
	if _, err := e.g.MergeInto(ctx, e.repo, rawGit(t, e.repo, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "m"); err != nil {
		t.Fatal(err)
	}
}

func TestPushRefusesProgramsFromIncludedConfig(t *testing.T) {
	e := newEnv(t)
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "p.sh")
	write(t, script, "#!/bin/sh\ntouch "+marker+"\nexit 1\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	remote := filepath.Join(t.TempDir(), "remote.git")
	rawGit(t, t.TempDir(), "init", "-q", "--bare", remote)
	rawGit(t, e.repo, "remote", "add", "origin", remote)
	inc := filepath.Join(t.TempDir(), "extra.cfg")
	write(t, inc, "[remote \"origin\"]\n\treceivepack = "+script+"\n")
	rawGit(t, e.repo, "config", "include.path", inc)
	wt := e.agent(t, "push")
	commitIn(t, wt, "p.txt", "p\n")
	err := e.g.Push(ctx, wt, "origin", "arbor/push")
	if err == nil || !strings.Contains(err.Error(), "Arbor will not run it") {
		t.Fatalf("err = %v, want a refusal", err)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("the program ran")
	}
}

func TestDeleteBranchCaseTricks(t *testing.T) {
	e := newEnv(t)
	e.agent(t, "other")
	child := e.agent(t, "child")
	commitIn(t, child, "c.txt", "c\n")
	if err := e.g.RemoveWorktree(ctx, e.repo, child, RemoveDiscard); err != nil {
		t.Fatal(err)
	}
	for _, into := range []string{"ARBOR/child", "Arbor/Child"} {
		if err := e.g.DeleteBranch(ctx, e.repo, "arbor/child", into, into); err == nil {
			t.Errorf("accepted %q as the target", into)
		}
	}
	if err := e.g.DeleteBranch(ctx, e.repo, "arbor/child", "ARBOR/other", "ARBOR/other"); err == nil {
		t.Error("accepted ARBOR/other as a parent")
	}
	if rawGit(t, e.repo, "branch", "--list", "arbor/child") == "" {
		t.Fatal("branch deleted")
	}
}
