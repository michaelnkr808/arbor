package testkit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeProgram(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func setPath(t *testing.T, dirs ...string) {
	t.Helper()
	t.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
}

func TestHideFromPathHidesTheNameInEveryFolderThatHoldsIt(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "first"), filepath.Join(root, "second")
	for _, dir := range []string{first, second} {
		writeProgram(t, dir, "claude")
		writeProgram(t, dir, "codex")
		writeProgram(t, dir, "other-"+filepath.Base(dir))
	}
	setPath(t, first, second)
	unhide := HideFromPath("claude", "codex")
	defer unhide()
	for _, name := range []string{"claude", "codex"} {
		if p, err := exec.LookPath(name); err == nil {
			t.Fatalf("%s is still found at %s", name, p)
		}
	}
	for _, name := range []string{"other-first", "other-second"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Fatalf("%s was hidden too: %v", name, err)
		}
	}
}

func TestHideFromPathKeepsTheOrderOfTheFolders(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "first"), filepath.Join(root, "second")
	writeProgram(t, first, "claude")
	writeProgram(t, first, "tool")
	writeProgram(t, second, "tool")
	setPath(t, first, second)
	unhide := HideFromPath("claude")
	defer unhide()
	p, err := exec.LookPath("tool")
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(filepath.Join(first, "tool"))
	if resolved != want {
		t.Fatalf("tool resolves to %s, want the one in the first folder %s", resolved, want)
	}
}

func TestHideFromPathLeavesMissingAndUnreadableFoldersAlone(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "missing")
	locked := filepath.Join(root, "locked")
	writeProgram(t, locked, "claude")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	good := filepath.Join(root, "good")
	writeProgram(t, good, "claude")
	writeProgram(t, good, "tool")
	setPath(t, missing, locked, good)
	unhide := HideFromPath("claude")
	defer unhide()
	if p, err := exec.LookPath("claude"); err == nil {
		t.Fatalf("claude is still found at %s", p)
	}
	if _, err := exec.LookPath("tool"); err != nil {
		t.Fatalf("tool was hidden: %v", err)
	}
}

func TestHideFromPathHidesASymlinkAndABrokenSymlink(t *testing.T) {
	root := t.TempDir()
	target := writeProgram(t, filepath.Join(root, "elsewhere"), "real-claude")
	links := filepath.Join(root, "links")
	if err := os.MkdirAll(links, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(links, "claude")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "nowhere"), filepath.Join(links, "codex")); err != nil {
		t.Fatal(err)
	}
	writeProgram(t, links, "tool")
	setPath(t, links)
	unhide := HideFromPath("claude", "codex")
	defer unhide()
	for _, name := range []string{"claude", "codex"} {
		if p, err := exec.LookPath(name); err == nil {
			t.Fatalf("%s is still found at %s", name, p)
		}
	}
	if _, err := exec.LookPath("tool"); err != nil {
		t.Fatalf("tool was hidden: %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("the real program was touched: %v", err)
	}
}

func TestHideFromPathKeepsToolsOfARelativeAndAnEmptyEntry(t *testing.T) {
	root := t.TempDir()
	writeProgram(t, filepath.Join(root, "bin"), "claude")
	writeProgram(t, filepath.Join(root, "bin"), "tool-bin")
	writeProgram(t, root, "codex")
	writeProgram(t, root, "tool-here")
	t.Chdir(root)
	setPath(t, "bin", "")
	unhide := HideFromPath("claude", "codex")
	defer unhide()
	for _, name := range []string{"claude", "codex"} {
		if p, err := exec.LookPath(name); err == nil {
			t.Fatalf("%s is still found at %s", name, p)
		}
	}
	for _, name := range []string{"tool-bin", "tool-here"} {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Fatalf("%s was lost: %v", name, err)
		}
		if err := exec.Command(p).Run(); err != nil {
			t.Fatalf("%s does not run: %v", name, err)
		}
	}
}

func TestHideFromPathDropsAFolderItCannotListThatHoldsAHiddenName(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can list every folder")
	}
	root := t.TempDir()
	closed := filepath.Join(root, "closed")
	writeProgram(t, closed, "claude")
	writeProgram(t, closed, "tool-closed")
	if err := os.Chmod(closed, 0o111); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
	good := filepath.Join(root, "good")
	writeProgram(t, good, "tool-good")
	setPath(t, closed, good)
	unhide := HideFromPath("claude")
	defer unhide()
	if p, err := exec.LookPath("claude"); err == nil {
		t.Fatalf("claude is still found at %s", p)
	}
	if _, err := exec.LookPath("tool-good"); err != nil {
		t.Fatalf("tool-good was lost: %v", err)
	}
}

func TestHideFromPathCleansUpAndPutsPathBack(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	root := t.TempDir()
	dir := filepath.Join(root, "bin")
	writeProgram(t, dir, "claude")
	other := filepath.Join(root, "bin2")
	writeProgram(t, other, "codex")
	setPath(t, dir, other)
	before := os.Getenv("PATH")
	unhide := HideFromPath("claude", "codex")
	if os.Getenv("PATH") == before {
		t.Fatal("PATH was not changed")
	}
	unhide()
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("the temp folder still holds %d entries after unhide", len(entries))
	}
	if got := os.Getenv("PATH"); got != before {
		t.Fatalf("PATH is %q after unhide, want %q", got, before)
	}
}

func TestHideFromPathWithNothingToHideLeavesNothingBehind(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	dir := t.TempDir()
	writeProgram(t, dir, "tool")
	setPath(t, dir)
	before := os.Getenv("PATH")
	unhide := HideFromPath("claude")
	if got := os.Getenv("PATH"); got != before {
		t.Fatalf("PATH changed to %q with nothing to hide", got)
	}
	unhide()
	entries, _ := os.ReadDir(tmp)
	if len(entries) != 0 {
		t.Fatalf("the temp folder holds %d entries", len(entries))
	}
}
