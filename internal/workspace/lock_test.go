package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSecondLockFailsUntilFirstReleases(t *testing.T) {
	home := t.TempDir()
	first, second := Open(home), Open(home) // two handles, like two Arbor windows
	lock, err := first.LockProject("proj", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.LockProject("proj", 0); !errors.Is(err, ErrLocked) {
		t.Fatalf("second lock error = %v, want ErrLocked", err)
	}
	other, err := second.LockProject("other", 0) // a different project is free
	if err != nil {
		t.Fatalf("a different project should lock: %v", err)
	}
	other.Release()

	lock.Release()
	lock.Release() // twice is fine
	again, err := second.LockProject("proj", 0)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	again.Release()
}

// The project lock is held for one piece of handling at a time, so a second
// window waits a moment for it: it gets it when the first lets go within the
// wait, and ErrLocked only after the whole wait.
func TestProjectLockWaitsForTheHolder(t *testing.T) {
	home := t.TempDir()
	first, second := Open(home), Open(home)
	lock, err := first.LockProject("proj", 0)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := second.LockProject("proj", 60*time.Millisecond); !errors.Is(err, ErrLocked) {
		t.Fatalf("error = %v, want ErrLocked", err)
	}
	if waited := time.Since(start); waited < 60*time.Millisecond {
		t.Errorf("gave up after %v, before the wait was over", waited)
	}
	go func() {
		time.Sleep(30 * time.Millisecond)
		lock.Release()
	}()
	got, err := second.LockProject("proj", 2*time.Second)
	if err != nil {
		t.Fatalf("the lock let go during the wait, but: %v", err)
	}
	got.Release()
}

func TestPersonalLocks(t *testing.T) {
	w := Open(t.TempDir())
	lock, err := w.LockProject(PersonalID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if _, err := w.LockProject(PersonalID, 0); !errors.Is(err, ErrLocked) {
		t.Errorf("Personal second lock error = %v", err)
	}
}

// The daily-log right is its own lock: one window has it, the project lock is
// not it, and it is free again once given back.
func TestProjectLogLockIsOneWindows(t *testing.T) {
	home := t.TempDir()
	first, second := Open(home), Open(home)
	log, err := first.LockProjectLog("proj")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.LockProjectLog("proj"); !errors.Is(err, ErrLocked) {
		t.Fatalf("second log lock error = %v, want ErrLocked", err)
	}
	project, err := second.LockProject("proj", 0)
	if err != nil {
		t.Fatalf("the log lock must not hold the project lock: %v", err)
	}
	project.Release()
	log.Release()
	again, err := second.LockProjectLog("proj")
	if err != nil {
		t.Fatalf("log lock after release: %v", err)
	}
	again.Release()
}

// A conversation's restore claim is one window's until given back.
func TestRestoreClaimIsOneWindows(t *testing.T) {
	home := t.TempDir()
	first, second := Open(home), Open(home)
	claim, err := first.LockRestore("conv-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.LockRestore("conv-a"); !errors.Is(err, ErrLocked) {
		t.Fatalf("second claim error = %v, want ErrLocked", err)
	}
	other, err := second.LockRestore("conv-b")
	if err != nil {
		t.Fatalf("another conversation is free: %v", err)
	}
	other.Release()
	claim.Release()
	again, err := second.LockRestore("conv-a")
	if err != nil {
		t.Fatalf("claim after release: %v", err)
	}
	again.Release()
}

// Giving a claim back deletes its file, so restoring/ does not pile up.
func TestRestoreClaimFileGoesWhenGivenBack(t *testing.T) {
	home := t.TempDir()
	w := Open(home)
	claim, err := w.LockRestore("conv-x")
	if err != nil {
		t.Fatal(err)
	}
	files := func() []string {
		m, _ := filepath.Glob(filepath.Join(home, "restoring", "*"))
		return m
	}
	if len(files()) != 1 {
		t.Fatalf("while held: %v", files())
	}
	claim.Release()
	if got := files(); len(got) != 0 {
		t.Fatalf("after give back: %v", got)
	}
	again, err := w.LockRestore("conv-x")
	if err != nil {
		t.Fatalf("claim after give back: %v", err)
	}
	again.Release()
}

// The first claim in a home sweeps the claim files an older Arbor left, but
// not a live claim's and not any file Arbor did not name that way.
func TestStaleRestoreClaimFilesSwept(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "restoring")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "0123456789abcdef01234567.lock")
	foreign := filepath.Join(dir, "notes.lock")
	for _, p := range []string{stale, foreign} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	live, err := Open(home).LockRestore("conv-live")
	if err != nil {
		t.Fatal(err)
	}
	defer live.Release()
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale claim file stayed: %v", err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("a file Arbor did not write was touched: %v", err)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "*.lock")); len(m) != 2 {
		t.Fatalf("live claim's file must stay: %v", m)
	}
}

// The sweep locks a stale file; meanwhile another window gives that path a new
// file and claims it. The sweep must not delete the live claim.
func TestSweepDoesNotDeleteAClaimMadeMeanwhile(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "restoring")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("conv-live"))
	stale := filepath.Join(dir, hex.EncodeToString(sum[:12])+".lock")
	if err := os.WriteFile(stale, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var live *Lock
	sweepAfterLock = func(path string) {
		if path != stale || live != nil {
			return
		}
		os.Remove(path) // the old file is given back and unlinked
		l, err := Open(home).LockRestore("conv-live")
		if err != nil {
			t.Errorf("claim made during the sweep: %v", err)
			return
		}
		live = l
	}
	defer func() { sweepAfterLock = nil }()
	trigger, err := Open(home).LockRestore("conv-other")
	if err != nil {
		t.Fatal(err)
	}
	defer trigger.Release()
	if live == nil {
		t.Fatal("the hook never ran")
	}
	defer live.Release()
	if _, err := Open(home).LockRestore("conv-live"); !errors.Is(err, ErrLocked) {
		t.Fatalf("the live claim was lost to the sweep: second claim error = %v", err)
	}
}

func TestNilLockReleaseIsSafe(t *testing.T) {
	var l *Lock
	l.Release()
}
