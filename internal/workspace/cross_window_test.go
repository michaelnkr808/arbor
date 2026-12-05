package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Two Arbor windows are two Workspace values on one home, each with its own
// in-process mutex: only the file lock keeps their read-modify-writes of a
// shared file from losing each other's change.

// changeFromTwoWindows runs n changes through each of two Workspace values on
// the same home at once; change gets the window and the change's number.
func changeFromTwoWindows(t *testing.T, a, b *Workspace, n int, change func(w *Workspace, i int) error) {
	t.Helper()
	// Every change waits its turn here; the short wait of the screen thread
	// would turn some into "try again".
	old := homeLockWait
	homeLockWait = 10 * time.Second
	t.Cleanup(func() { homeLockWait = old })
	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	for i := 0; i < n; i++ {
		for j, w := range []*Workspace{a, b} {
			wg.Add(1)
			go func(w *Workspace, i int) {
				defer wg.Done()
				if err := change(w, i); err != nil {
					errs <- err
				}
			}(w, 2*i+j)
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestTwoWindowsKeepEachOthersProjectChanges(t *testing.T) {
	a := newWS(t)
	b := Open(a.Home())
	p, err := a.AddProject(mkdir(t, "proj"))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetProjectLead(p.ID, "lead"); err != nil {
		t.Fatal(err)
	}
	const n = 20
	changeFromTwoWindows(t, a, b, n, func(w *Workspace, i int) error {
		return w.AddSpecialist(p.ID, fmt.Sprintf("spec-%d", i))
	})
	got, _, err := b.ProjectByID(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Specialists) != 2*n {
		t.Errorf("%d of %d specialists kept: one window's save dropped the other's", len(got.Specialists), 2*n)
	}
}

func TestTwoWindowsKeepEachOthersAddedProjects(t *testing.T) {
	a := newWS(t)
	b := Open(a.Home())
	const n = 10
	dirs := make([]string, 2*n)
	for i := range dirs {
		dirs[i] = mkdir(t, fmt.Sprintf("proj-%d", i))
	}
	changeFromTwoWindows(t, a, b, n, func(w *Workspace, i int) error {
		_, err := w.AddProject(dirs[i])
		return err
	})
	got, err := a.ListProjects()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2*n+1 { // and Personal
		t.Errorf("%d of %d projects kept: one window's save dropped the other's", len(got)-1, 2*n)
	}
}

func TestTwoWindowsKeepEachOthersFilings(t *testing.T) {
	a := newWS(t)
	b := Open(a.Home())
	const n = 20
	changeFromTwoWindows(t, a, b, n, func(w *Workspace, i int) error {
		return w.SetAgentFiling(fmt.Sprintf("agent-%d", i), "proj")
	})
	got, err := a.AgentFilings()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2*n {
		t.Errorf("%d of %d filings kept: one window's save dropped the other's", len(got), 2*n)
	}
}

// A settings switch flipped in one window (UpdateNotify) keeps the mutes
// another window adds at the same time.
func TestTwoWindowsKeepMutesAcrossASwitch(t *testing.T) {
	a := newWS(t)
	b := Open(a.Home())
	const n = 20
	changeFromTwoWindows(t, a, b, n, func(w *Workspace, i int) error {
		if i%2 == 0 {
			_, err := w.UpdateNotify(func(c *NotifyConfig) { c.QuietNotices = !c.QuietNotices })
			return err
		}
		_, err := w.SetMuted(fmt.Sprintf("agent-%d", i), true)
		return err
	})
	got, err := a.LoadNotify()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Muted) != n || !got.QuietNotices { // n flips: back on
		t.Errorf("%d of %d mutes kept, quiet notices %v", len(got.Muted), n, got.QuietNotices)
	}
}

// A change finds the home's file lock held by another window: it says so
// ("try again") after a short wait instead of freezing the screen, and while
// it waits this window's other readers are not held up (the file lock is
// taken before Workspace.mu).
func TestAHeldHomeLockIsReportedNotWaitedFor(t *testing.T) {
	w := newWS(t)
	p, err := w.AddProject(mkdir(t, "proj"))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetProjectLead(p.ID, "lead"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		lock   string
		change func() error
		read   func() error
	}{
		{projectsLock, func() error { return w.AddSpecialist(p.ID, "spec") }, func() error { _, err := w.ListProjects(); return err }},
		{agentFilingLock, func() error { return w.SetAgentFiling("agent", p.ID) }, func() error { _, err := w.AgentFilings(); return err }},
		{notifyLock, func() error { _, err := w.SetMuted("agent", true); return err }, func() error { _, err := w.LoadNotify(); return err }},
	} {
		t.Run(c.lock, func(t *testing.T) {
			f, err := os.OpenFile(filepath.Join(w.Home(), c.lock), os.O_CREATE|os.O_RDWR, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			err = c.change()
			if d := time.Since(start); d > 500*time.Millisecond {
				t.Errorf("waited %v for the lock", d.Round(10*time.Millisecond))
			}
			if err == nil || !strings.Contains(err.Error(), "another Arbor window is busy") || !strings.Contains(err.Error(), "try again") {
				t.Errorf("change with the lock held: %v", err)
			}

			// A longer wait, to see that the readers go on meanwhile.
			old := homeLockWait
			homeLockWait = time.Second
			defer func() { homeLockWait = old }()
			done := make(chan struct{})
			go func() { defer close(done); _ = c.change() }()
			time.Sleep(100 * time.Millisecond)
			start = time.Now()
			if err := c.read(); err != nil {
				t.Fatal(err)
			}
			if d := time.Since(start); d > 300*time.Millisecond {
				t.Errorf("a reader waited %v behind a change waiting for the file lock", d.Round(10*time.Millisecond))
			}
			<-done
		})
	}
}

func TestTwoWindowsKeepEachOthersMutes(t *testing.T) {
	a := newWS(t)
	b := Open(a.Home())
	const n = 20
	changeFromTwoWindows(t, a, b, n, func(w *Workspace, i int) error {
		_, err := w.SetMuted(fmt.Sprintf("agent-%d", i), true)
		return err
	})
	got, err := a.LoadNotify()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Muted) != 2*n {
		t.Errorf("%d of %d mutes kept: one window's save dropped the other's", len(got.Muted), 2*n)
	}
}
