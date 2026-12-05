package gitwork

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fix 1: an ignored file in the target must not be overwritten by a merge.
func TestMergeRefusesToOverwriteIgnoredFile(t *testing.T) {
	for _, rel := range []string{"local.log", "ignored/deep/x.txt"} {
		t.Run(rel, func(t *testing.T) {
			e := newEnv(t)
			child := e.agent(t, "child")
			write(t, filepath.Join(child, rel), "from child\n")
			rawGit(t, child, "add", "-f", rel) // the branch starts tracking an ignored path
			rawGit(t, child, "commit", "-q", "-m", "track it")

			mine := filepath.Join(e.repo, filepath.FromSlash(rel))
			write(t, mine, "my local file\n")
			head := rawGit(t, e.repo, "rev-parse", "HEAD")
			if rawGit(t, e.repo, "status", "--porcelain") != "" {
				t.Fatal("the target should look clean")
			}
			_, err := e.g.MergeInto(ctx, e.repo, rawGit(t, e.repo, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "m")
			if !errors.Is(err, ErrIgnoredInTheWay) || !strings.Contains(err.Error(), rel) {
				t.Fatalf("err = %v, want ErrIgnoredInTheWay naming %s", err, rel)
			}
			if readFile(t, mine) != "my local file\n" || rawGit(t, e.repo, "rev-parse", "HEAD") != head {
				t.Fatal("the refused merge changed the target")
			}
			// With the file moved away the merge goes through.
			if err := os.Remove(mine); err != nil {
				t.Fatal(err)
			}
			if _, err := e.g.MergeInto(ctx, e.repo, rawGit(t, e.repo, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "m"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Fix 2: the merge uses the commit that was shown, not wherever the branch is now.
func TestMergeIntoRefusesMovedBranch(t *testing.T) {
	e := newEnv(t)
	child := e.agent(t, "child")
	commitIn(t, child, "one.txt", "1\n")
	shown := tip(t, e.repo, "arbor/child")
	commitIn(t, child, "two.txt", "2\n") // the child moved after the confirm pane
	head := rawGit(t, e.repo, "rev-parse", "HEAD")
	if _, err := e.g.MergeInto(ctx, e.repo, rawGit(t, e.repo, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", shown, "m"); !errors.Is(err, ErrBranchMoved) {
		t.Fatalf("err = %v, want ErrBranchMoved", err)
	}
	if rawGit(t, e.repo, "rev-parse", "HEAD") != head {
		t.Fatal("HEAD moved")
	}
	if _, err := e.g.MergeInto(ctx, e.repo, rawGit(t, e.repo, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", "HEAD", "m"); !errors.Is(err, ErrBranchMoved) {
		t.Fatalf("a different commit was accepted: %v", err)
	}
	// Merging the right commit merges exactly it (an abbreviated id works too).
	now := tip(t, e.repo, "arbor/child")
	if _, err := e.g.MergeInto(ctx, e.repo, rawGit(t, e.repo, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", now[:12], "m"); err != nil {
		t.Fatal(err)
	}
	if rawGit(t, e.repo, "rev-parse", "HEAD^2") != now {
		t.Fatal("the second parent is not the shown commit")
	}
}

// Fix 3: a push must not run programs named in the repository's config.
func TestPushRefusesRepoPrograms(t *testing.T) {
	for _, kv := range [][2]string{
		{"remote.origin.receivepack", "RUN"},
		{"remote.origin.uploadpack", "RUN"},
		{"core.sshCommand", "RUN"},
		{"core.askPass", "RUN"},
		{"core.gitProxy", "RUN"},
		{"remote.origin.proxy", "http://127.0.0.1:1"},
		{"http.proxy", "http://127.0.0.1:1"},
	} {
		t.Run(kv[0], func(t *testing.T) {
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
			v := kv[1]
			if v == "RUN" {
				v = script
			}
			rawGit(t, e.repo, "config", kv[0], v)
			wt := e.agent(t, "push")
			commitIn(t, wt, "p.txt", "p\n")
			err := e.g.Push(ctx, wt, "origin", "arbor/push")
			if err == nil || !strings.Contains(err.Error(), "Arbor will not run it") {
				t.Fatalf("err = %v, want a refusal", err)
			}
			if _, statErr := os.Stat(marker); statErr == nil {
				t.Fatal("the program ran")
			}
			if got := rawGit(t, remote, "for-each-ref"); got != "" {
				t.Fatalf("something was pushed: %q", got)
			}
		})
	}
}

// Fix 3, second part: only the one branch goes, never tags or submodules.
func TestPushSendsOnlyTheBranch(t *testing.T) {
	e := newEnv(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	rawGit(t, t.TempDir(), "init", "-q", "--bare", remote)
	rawGit(t, e.repo, "remote", "add", "origin", remote)
	rawGit(t, e.repo, "config", "push.followTags", "true")
	rawGit(t, e.repo, "config", "push.recurseSubmodules", "on-demand")
	wt := e.agent(t, "push")
	commitIn(t, wt, "p.txt", "p\n")
	rawGit(t, wt, "tag", "-a", "-m", "release", "v1")
	if err := e.g.Push(ctx, wt, "origin", "arbor/push"); err != nil {
		t.Fatal(err)
	}
	if got := rawGit(t, remote, "for-each-ref", "--format=%(refname)"); got != "refs/heads/arbor/push" {
		t.Fatalf("remote refs = %q, want only the branch", got)
	}
}

// Fix 4: temp-index work must write nothing under .git, even with a split index.
func TestSnapshotWritesNothingUnderGitWithSplitIndex(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "split")
	rawGit(t, wt, "update-index", "--split-index")
	gitDir := rawGit(t, wt, "rev-parse", "--git-dir")
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(wt, gitDir)
	}
	common := rawGit(t, wt, "rev-parse", "--git-common-dir")
	if !filepath.IsAbs(common) {
		common = filepath.Join(wt, common)
	}
	list := func() string {
		var names []string
		for _, root := range []string{gitDir, common} {
			entries, _ := os.ReadDir(root)
			for _, en := range entries {
				names = append(names, filepath.Join(root, en.Name()))
			}
		}
		return strings.Join(names, "\n")
	}
	write(t, filepath.Join(wt, "new.go"), "package x\n")
	write(t, filepath.Join(wt, "f.txt"), "changed\n")
	before := list()
	if _, err := e.g.Snapshot(ctx, wt, "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.g.Diff(ctx, wt, "HEAD", 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.g.DiffStat(ctx, wt, "HEAD"); err != nil {
		t.Fatal(err)
	}
	if after := list(); after != before {
		t.Fatalf("files under .git changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// Fix 5: git runs in the path that was checked, not the raw one.
func TestGitRunsInTheCheckedPath(t *testing.T) {
	e := newEnv(t)
	e.agent(t, "a1") // the legitimate <home>/worktrees/p1/a1
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	evil := filepath.Join(outside, "a1")
	rawGit(t, e.repo, "worktree", "add", "-q", "-b", "arbor/evil", evil)
	write(t, filepath.Join(evil, "dirty.txt"), "x")
	p1 := filepath.Join(e.g.Home(), "worktrees", "p1")
	if err := os.Symlink(filepath.Join(outside, "inner"), filepath.Join(p1, "link")); err != nil {
		t.Fatal(err)
	}
	// Lexically this cleans to <p1>/a1 (inside); the kernel resolves link/.. to <outside>/a1.
	raw := p1 + "/link/../a1"
	head := rawGit(t, evil, "rev-parse", "HEAD")
	_, _ = e.g.CommitAll(ctx, raw, "m")
	if rawGit(t, evil, "rev-parse", "HEAD") != head || !strings.Contains(rawGit(t, evil, "status", "--porcelain"), "dirty.txt") {
		t.Fatal("git ran in the raw path outside Arbor's home")
	}
	if _, err := e.g.Snapshot(ctx, raw, "p"); err != nil {
		t.Fatal(err)
	}
	if rawGit(t, evil, "rev-parse", "HEAD") != head {
		t.Fatal("outside worktree changed")
	}
}

// Fix 6: deleting a branch needs a real merged target.
func TestDeleteBranchTargets(t *testing.T) {
	e := newEnv(t)
	parent := e.agent(t, "parent")
	child := e.agent(t, "child")
	commitIn(t, child, "c.txt", "c\n")
	if err := e.g.RemoveWorktree(ctx, e.repo, child, RemoveDiscard); err != nil {
		t.Fatal(err)
	}
	// Itself.
	if err := e.g.DeleteBranch(ctx, e.repo, "arbor/child", "arbor/child", "arbor/child"); err == nil {
		t.Fatal("deleted a branch against itself")
	}
	// Another arbor branch that is not the recorded parent.
	if err := e.g.DeleteBranch(ctx, e.repo, "arbor/child", "arbor/parent", ""); err == nil {
		t.Fatal("accepted an arbor branch that is not the recorded parent")
	}
	// The recorded parent, but the child is not merged into it.
	if err := e.g.DeleteBranch(ctx, e.repo, "arbor/child", "arbor/parent", "arbor/parent"); err == nil {
		t.Fatal("deleted an unmerged branch")
	}
	// Not a local branch: HEAD, a commit id, a tag.
	rawGit(t, e.repo, "tag", "t1", tip(t, e.repo, "arbor/child"))
	for _, into := range []string{"HEAD", tip(t, e.repo, "arbor/child"), "t1"} {
		if err := e.g.DeleteBranch(ctx, e.repo, "arbor/child", into, ""); err == nil {
			t.Fatalf("accepted %q as the target", into)
		}
	}
	if rawGit(t, e.repo, "branch", "--list", "arbor/child") == "" {
		t.Fatal("branch deleted by a refused call")
	}
	// Merge into the parent, then deleting against that parent works.
	if _, err := e.g.MergeInto(ctx, parent, rawGit(t, parent, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "m"); err != nil {
		t.Fatal(err)
	}
	if err := e.g.DeleteBranch(ctx, e.repo, "arbor/child", "arbor/parent", "arbor/parent"); err != nil {
		t.Fatal(err)
	}
}
