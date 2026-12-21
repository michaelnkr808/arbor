package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"syscall"
	"time"
)

// ErrLocked means another Arbor window holds the project's lock right now
// (it is in the middle of a change to the project), or an older Arbor build
// that keeps the lock for as long as it has the project open does.
var ErrLocked = errors.New("project is open in another Arbor window")

// Lock is a claim on one file lock. The operating system drops the claim
// when the process ends, even if it crashes, so a lock is never left behind.
type Lock struct {
	file *os.File
	// removeOnRelease is the file to delete when the claim is given back (a
	// restore claim's file; a project lock's file stays).
	removeOnRelease string
}

// LockProject takes a project's lock (Personal included): an flock on
// projects/<id>/lock. Arbor holds it for one piece of handling at a time (a
// change to the project and its save), never while the project is merely
// open, so every Arbor window can have the same project open. It waits up to
// wait for another holder, in this process or any other, and then returns
// ErrLocked; a wait of zero tries once.
//
// One window holds at most one project's lock at a time, so two windows never
// wait on each other in a circle.
func (w *Workspace) LockProject(id string, wait time.Duration) (*Lock, error) {
	path := filepath.Join(w.projectDir(id), "lock")
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return nil, fmt.Errorf("create folder for %s: %w", path, err)
	}
	return flockFor(path, wait, ErrLocked)
}

// LockProjectLog takes the right to write a project's daily-log lines that
// every window would otherwise write once each (an agent's state change seen
// by the poll): an flock on projects/<id>/log.lock, never waited for. The
// window that holds it keeps it until it quits (every window keeps every
// listed project's records, open or not); ErrLocked means another window has
// it.
func (w *Workspace) LockProjectLog(id string) (*Lock, error) {
	path := filepath.Join(w.projectDir(id), "log.lock")
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return nil, fmt.Errorf("create folder for %s: %w", path, err)
	}
	return flockFor(path, 0, ErrLocked)
}

// LockRestore claims the restore of one conversation (a Claude session id),
// for every Arbor window: an flock on restoring/<hash>.lock in Arbor's home,
// never waited for. A window takes it, under the project's lock, when it
// decides to restore an agent stopped by a restart, and gives it back once
// the restore's result is recorded; ErrLocked means another window is
// restoring that conversation right now. The operating system drops it when
// the window's process ends, so a window that dies mid-restore leaves no
// claim behind. A window's look at the claim (RestoreClaimed) never makes it
// fail.
func (w *Workspace) LockRestore(conversation string) (*Lock, error) {
	path := w.restoreClaimPath(conversation)
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return nil, fmt.Errorf("create folder for %s: %w", path, err)
	}
	// A claim's file is deleted by whoever gives the claim back, so after
	// taking the flock make sure the file is still the one on disk: another
	// window may have deleted it between our open and our lock.
	for try := 0; try < 5; try++ {
		l, err := claimFlock(path)
		if errors.Is(err, ErrLocked) && try < 3 {
			// The folder's sweep may hold a stale file's lock for a moment;
			// a real claim by another window outlasts these short tries.
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if err != nil {
			return nil, err
		}
		held, herr := l.file.Stat()
		onDisk, derr := os.Stat(path)
		if herr == nil && derr == nil && os.SameFile(held, onDisk) {
			l.removeOnRelease = path
			if _, done := sweptClaimFolders.LoadOrStore(filepath.Dir(path), true); !done {
				sweepStaleRestoreClaims(filepath.Dir(path))
			}
			return l, nil
		}
		l.Release()
	}
	return nil, fmt.Errorf("claim file %s keeps being replaced", path)
}

// restoreClaimPath is the file of a conversation's restore claim.
func (w *Workspace) restoreClaimPath(conversation string) string {
	sum := sha256.Sum256([]byte(conversation))
	return filepath.Join(w.home, "restoring", hex.EncodeToString(sum[:12])+".lock")
}

// RestoreClaimed reports whether some Arbor window (this one included) holds
// the restore claim of conversation right now. It is a look only: it never
// makes the claim's file, never waits, and never takes the claim. It holds a
// shared flock on the file for an instant (the one way to ask the operating
// system whether an flock is held), and a claim that tries the file in that
// instant waits it out instead of failing (claimFlock). A file a dead window
// left is not locked, so it never reads as claimed.
func (w *Workspace) RestoreClaimed(conversation string) bool {
	path := w.restoreClaimPath(conversation)
	for try := 0; try < 3; try++ {
		f, err := os.Open(path) // no O_CREATE: no file, no claim
		if err != nil {
			return false
		}
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
		if err != nil {
			f.Close()
			return errors.Is(err, syscall.EWOULDBLOCK) // an exclusive holder: a claim
		}
		held, herr := f.Stat()
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
		onDisk, derr := os.Stat(path)
		if herr != nil || derr != nil || os.SameFile(held, onDisk) {
			return false // free (or gone since): no claim
		}
		// The file was given back and made again since our open: look at the new one.
	}
	return false
}

// claimFlock takes the exclusive flock of a restore claim's file, never
// waiting for a real holder: ErrLocked when another claim (or the sweep)
// holds it. A holder that has it only shared is a look (RestoreClaimed),
// which lets go at once: claimFlock waits that out, up to lookWait, so a look
// never makes a claim fail. Looks hold the file for microseconds, so the
// wait is that long in practice; the worst case is lookWait per try of
// LockRestore, a few seconds in all, on the caller's thread. Two claims whose
// shared tries kept meeting for the whole lookWait would both be refused (no
// window restores the agent, the owner presses again): that takes lockstep
// for a second, and errs on the safe side.
func claimFlock(path string) (*Lock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	deadline := time.Now().Add(lookWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return &Lock{file: f}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, fmt.Errorf("lock %s: %w", path, err)
		}
		// Shared is free only when nobody holds it exclusive: then the
		// holders are looks.
		if syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil || time.Now().After(deadline) {
			f.Close()
			return nil, ErrLocked
		}
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		time.Sleep(time.Millisecond)
	}
}

// lookWait is how long a claim waits out looks that hold its file shared (a
// look holds it for an instant; this is far longer).
const lookWait = time.Second

// restoreClaimFile is the name LockRestore gives a claim's file: 24 hex digits
// and ".lock". The sweep touches nothing else in the folder.
var restoreClaimFile = regexp.MustCompile(`^[0-9a-f]{24}\.lock$`)

// sweptClaimFolders is the claim folders already swept by this process.
var sweptClaimFolders sync.Map

// sweepStaleRestoreClaims deletes the claim files an older Arbor left behind
// (a claim's file used to stay after it was given back) and the ones a window
// that died left. A file whose lock is taken now belongs to a live claim and
// stays. It runs once per window, and only touches files named like Arbor's.
func sweepStaleRestoreClaims(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !restoreClaimFile.MatchString(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		l, err := flockFor(path, 0, ErrLocked)
		if err != nil {
			continue // held by a live claim, or unreadable: leave it
		}
		if sweepAfterLock != nil {
			sweepAfterLock(path)
		}
		// Another window may have claimed, given back and made a new file at
		// this path since we opened it: only remove the file we hold.
		held, herr := l.file.Stat()
		onDisk, derr := os.Stat(path)
		if herr == nil && derr == nil && os.SameFile(held, onDisk) {
			os.Remove(path)
		}
		l.Release()
	}
}

// sweepAfterLock is a test hook: it runs after the sweep locked a file and
// before it checks the file is still the one on disk.
var sweepAfterLock func(path string)

// Release gives the lock back. It is safe to call on a nil Lock or twice.
func (l *Lock) Release() {
	if l == nil || l.file == nil {
		return
	}
	if l.removeOnRelease != "" {
		os.Remove(l.removeOnRelease) // while the flock is still held
	}
	l.file.Close() // closing the file drops the flock
	l.file = nil
}
