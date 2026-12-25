package musecli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const idD = "01a286b3-9561-73c0-91de-6d3e27c891f9"

func TestTheSessionAProcessHoldsIsTheOneItsLockNamesInAFolderOthersShare(t *testing.T) {
	data, work := t.TempDir(), t.TempDir()
	now := time.Now()
	session(t, data, now.AddDate(0, 0, -40), idA, work, lockOf(os.Getpid(), "mac"))
	session(t, data, now, idB, work, lockOf(os.Getppid(), "mac"))
	session(t, data, now, idC, work, "")
	museRunning(t, now.Add(-time.Hour))
	locks := ReadLocks(data, os.Getpid(), os.Getppid())
	for pid, want := range map[int]string{os.Getpid(): idA, os.Getppid(): idB} {
		if id, why := locks.Held(work, pid, nil); id != want || why != "" {
			t.Errorf("process %d: %q %q, want %s", pid, id, why, want)
		}
		if !Names(data, want, pid) {
			t.Errorf("%s does not name process %d", want, pid)
		}
	}
	if Names(data, idB, os.Getpid()) || Names(data, idC, 0) || Names(data, "", os.Getpid()) {
		t.Error("a lock names a process it does not hold")
	}
}

func TestALockThatDoesNotProveOneSessionGivesNone(t *testing.T) {
	now, pid := time.Now(), os.Getpid()
	for name, c := range map[string]struct {
		lock  func(t *testing.T, data, work string)
		proc  proc
		blind bool
		pid   int
		ended []string
		want  string
	}{
		"no session at all": {want: "no session lock of Muse Code's names its process"},
		"a missing lock": {lock: func(t *testing.T, data, work string) {
			if err := os.Remove(filepath.Join(session(t, data, now, idA, work, ""), ".session.lock")); err != nil {
				t.Fatal(err)
			}
		}, want: "no session lock of Muse Code's names its process"},
		"a lock let go of": {lock: func(t *testing.T, data, work string) { session(t, data, now, idA, work, "") },
			want: "no session lock of Muse Code's names its process"},
		"a lock of another process": {lock: func(t *testing.T, data, work string) { session(t, data, now, idA, work, lockOf(os.Getppid(), "mac")) },
			want: "no session lock of Muse Code's names its process"},
		"a lock older than its process": {lock: func(t *testing.T, data, work string) {
			old := now.Add(-2 * time.Hour)
			if err := os.Chtimes(filepath.Join(session(t, data, now, idA, work, lockOf(pid, "mac")), ".session.lock"), old, old); err != nil {
				t.Fatal(err)
			}
		}, want: "no session lock of Muse Code's names its process"},
		"two sessions": {lock: func(t *testing.T, data, work string) {
			session(t, data, now, idA, work, lockOf(pid, "mac"))
			session(t, data, now, idB, work, lockOf(pid, "mac"))
		}, want: "more than one session lock of Muse Code's names its process"},
		"a second session of another folder": {lock: func(t *testing.T, data, work string) {
			session(t, data, now, idA, work, lockOf(pid, "mac"))
			session(t, data, now, idB, t.TempDir(), lockOf(pid, "mac"))
		}, want: "more than one session lock of Muse Code's names its process"},
		"a session of another folder": {lock: func(t *testing.T, data, work string) { session(t, data, now, idA, t.TempDir(), lockOf(pid, "mac")) },
			want: "the session its process has open is not one of this agent's folder"},
		"a session :close ended": {lock: func(t *testing.T, data, work string) { session(t, data, now, idA, work, lockOf(pid, "mac")) },
			ended: []string{idA}, want: "its process has a session open that :close ended"},
		"a process that is not Muse Code": {lock: func(t *testing.T, data, work string) { session(t, data, now, idA, work, lockOf(pid, "mac")) },
			proc: proc{name: "/bin/zsh", start: now.Add(-time.Hour)}, want: "Arbor can't confirm that its process is Muse Code"},
		"a process ps can't answer for": {lock: func(t *testing.T, data, work string) { session(t, data, now, idA, work, lockOf(pid, "mac")) },
			blind: true, want: "Arbor can't confirm that its process is Muse Code"},
		"no process": {lock: func(t *testing.T, data, work string) { session(t, data, now, idA, work, lockOf(pid, "mac")) },
			pid: -1, want: "its process is not running"},
		"a lock that can't be read": {lock: func(t *testing.T, data, work string) {
			session(t, data, now, idA, work, lockOf(pid, "mac"))
			session(t, data, now, idB, work, strings.Repeat("x", maxLock+1))
		}, want: "it couldn't read Muse Code's session locks (the lock of Muse Code's session " + idB + " can't be read)"},
	} {
		t.Run(name, func(t *testing.T) {
			data, work := t.TempDir(), t.TempDir()
			if err := os.MkdirAll(filepath.Join(data, "sessions"), 0o755); err != nil {
				t.Fatal(err)
			}
			if c.lock != nil {
				c.lock(t, data, work)
			}
			museRunning(t, now.Add(-time.Hour))
			if c.proc.name != "" || c.blind {
				procOf = func(int) (proc, bool) { return c.proc, !c.blind }
			}
			asked := pid
			if c.pid != 0 {
				asked = c.pid
			}
			if id, why := ReadLocks(data, asked).Held(work, asked, c.ended); id != "" || why != c.want {
				t.Errorf("held %q, why %q, want %q", id, why, c.want)
			}
		})
	}
}

func TestTheLocksAnEndedProcessLeftAreTheOnesWrittenSinceItStarted(t *testing.T) {
	data, work := t.TempDir(), t.TempDir()
	now := time.Now()
	session(t, data, now, idA, work, lockOf(999999, "mac"))
	old := now.Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(session(t, data, now, idD, work, lockOf(999999, "mac")), ".session.lock"), old, old); err != nil {
		t.Fatal(err)
	}
	if ids, err := ReadLocksSince(data, now.Add(-time.Hour)).Left(999999, now.Add(-time.Hour)); err != nil || len(ids) != 1 || ids[0] != idA {
		t.Errorf("left %v, %v", ids, err)
	}
	if ids, err := ReadLocksSince(data, now.Add(-time.Hour)).Left(999998, now.Add(-time.Hour)); err != nil || len(ids) != 0 {
		t.Errorf("another process left %v, %v", ids, err)
	}
	if _, err := ReadLocksSince("", now).Left(999999, now); err == nil {
		t.Error("no folder and no error")
	}
}

func TestALockThatCantBeReadCountsOnlyWhenItIsNotOlderThanTheProcess(t *testing.T) {
	data, work := t.TempDir(), t.TempDir()
	now, pid := time.Now(), os.Getpid()
	session(t, data, now, idA, work, lockOf(pid, "mac"))
	bad := filepath.Join(session(t, data, now.AddDate(0, 0, -40), idB, t.TempDir(), strings.Repeat("x", maxLock+1)), ".session.lock")
	started := now.Add(-time.Hour)
	museRunning(t, started)
	for _, c := range []struct {
		written time.Time
		blocks  bool
	}{{started.Add(-time.Minute), false}, {started, true}, {now, true}} {
		if err := os.Chtimes(bad, c.written, c.written); err != nil {
			t.Fatal(err)
		}
		id, why := ReadLocks(data, pid).Held(work, pid, nil)
		if blocked := id == ""; blocked != c.blocks || blocked != strings.Contains(why, idB+" can't be read") {
			t.Errorf("written %v: held %q, why %q", c.written.Sub(started), id, why)
		}
		if _, err := ReadLocksSince(data, started).Left(pid, started); (err != nil) != c.blocks {
			t.Errorf("written %v: left error %v", c.written.Sub(started), err)
		}
	}
}

func TestOneReadServesProcessesThatStartedAtDifferentTimes(t *testing.T) {
	data, work := t.TempDir(), t.TempDir()
	now, old, young := time.Now(), os.Getppid(), os.Getpid()
	wrote := now.Add(-time.Hour)
	for id, l := range map[string]string{idA: lockOf(old, "mac"), idB: lockOf(young, "mac"), idC: strings.Repeat("x", maxLock+1)} {
		if err := os.Chtimes(filepath.Join(session(t, data, now, id, work, l), ".session.lock"), wrote, wrote); err != nil {
			t.Fatal(err)
		}
	}
	session(t, data, now, idD, work, lockOf(young, "mac"))
	museRunning(t, now)
	procOf = func(pid int) (proc, bool) {
		if pid == old {
			return proc{name: "muse", start: now.Add(-2 * time.Hour)}, true
		}
		return proc{name: "muse", start: now.Add(-time.Minute)}, true
	}
	locks := ReadLocks(data, young, old)
	if id, why := locks.Held(work, young, nil); id != idD || why != "" {
		t.Errorf("the young one: %q %q", id, why)
	}
	if id, why := locks.Held(work, old, nil); id != "" || !strings.Contains(why, idC+" can't be read") {
		t.Errorf("the old one: %q %q", id, why)
	}
}

func TestLocksOlderThanEveryAskedProcessAreNotOpened(t *testing.T) {
	data, work := t.TempDir(), t.TempDir()
	now, pid := time.Now(), os.Getpid()
	past := now.Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(session(t, data, now, idA, work, lockOf(pid, "mac")), ".session.lock"), past, past); err != nil {
		t.Fatal(err)
	}
	session(t, data, now, idB, work, lockOf(pid, "mac"))
	museRunning(t, now.Add(-time.Hour))
	if l := ReadLocks(data, pid); len(l.byPID[pid]) != 1 || filepath.Base(l.byPID[pid][0].dir) != idB {
		t.Errorf("read %+v", l.byPID)
	}
	if l := ReadLocks(data); l.byPID != nil {
		t.Errorf("read %+v with no process asked", l.byPID)
	}
}
