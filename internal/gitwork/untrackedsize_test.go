package gitwork

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// UntrackedSize: the read-only size check that must come before a branch
// writes anything. It runs git with the same hardening as everything else.

func TestUntrackedSizeCountsNewUnignoredFilesOnlyAndWritesNothing(t *testing.T) {
	e := newEnv(t)
	write(t, filepath.Join(e.repo, "new.txt"), strings.Repeat("x", 1000))
	write(t, filepath.Join(e.repo, "ignored", "big.bin"), strings.Repeat("y", 5000)) // ignored by .gitignore
	write(t, filepath.Join(e.repo, "debug.log"), strings.Repeat("z", 7000))          // ignored
	write(t, filepath.Join(e.repo, ".env"), strings.Repeat("s", 9000))               // secret: the snapshot refuses it, it is not counted
	before := rawGit(t, e.repo, "status", "--porcelain")
	n, err := e.g.UntrackedSize(ctx, e.repo)
	if err != nil || n != 1000 {
		t.Fatalf("size = %d %v, want 1000", n, err)
	}
	if after := rawGit(t, e.repo, "status", "--porcelain"); after != before {
		t.Errorf("the check changed the repository: %q -> %q", before, after)
	}
	// an Arbor worktree works too
	wt := e.agent(t, "u1")
	write(t, filepath.Join(wt, "w.txt"), strings.Repeat("w", 300))
	if n, err := e.g.UntrackedSize(ctx, wt); err != nil || n != 300 {
		t.Errorf("worktree size = %d %v", n, err)
	}
	if _, err := e.g.UntrackedSize(ctx, "relative/path"); err == nil {
		t.Error("a relative folder was accepted")
	}
}

func TestUntrackedSizeNeverRunsARepoConfiguredFsmonitor(t *testing.T) {
	e := newEnv(t)
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "mon.sh")
	write(t, script, "#!/bin/sh\ntouch "+marker+"\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	rawGit(t, e.repo, "config", "core.fsmonitor", script)
	rawGit(t, e.repo, "config", "filter.evil.clean", script)
	write(t, filepath.Join(e.repo, ".gitattributes"), "*.txt filter=evil\n")
	write(t, filepath.Join(e.repo, "n.txt"), "new\n")
	_ = os.Remove(marker)
	if _, err := e.g.UntrackedSize(ctx, e.repo); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a program named in the repository's configuration ran")
	}
}
