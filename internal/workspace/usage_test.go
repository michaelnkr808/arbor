package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestClaudeUsageRoundTripAndMissingFile(t *testing.T) {
	w := newWS(t)
	got, err := w.ClaudeUsage()
	if err != nil || len(got) != 0 {
		t.Fatalf("fresh home: %v %v", got, err)
	}
	seen := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	in := map[string]UsageFigure{
		"five_hour": {Label: "5 hours", Used: 0.12, SeenAt: seen},
		"seven_day": {Label: "week", Used: 0.42, ResetsAt: seen.Add(48 * time.Hour), SeenAt: seen},
	}
	if err := w.SaveClaudeUsage(in); err != nil {
		t.Fatal(err)
	}
	got, err = w.ClaudeUsage()
	if err != nil || len(got) != 2 || got["seven_day"].Used != 0.42 || !got["five_hour"].SeenAt.Equal(seen) {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	// Atomic write: no temp file is left behind.
	files, _ := filepath.Glob(filepath.Join(w.Home(), "write-*.tmp"))
	if len(files) != 0 {
		t.Errorf("temp files left: %v", files)
	}
}

func TestClaudeUsageDamagedFileIsAnError(t *testing.T) {
	w := newWS(t)
	if err := os.MkdirAll(w.Home(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.claudeUsagePath(), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ClaudeUsage(); err == nil {
		t.Error("a damaged file read as fine")
	}
}

// Only a lock held by another save skips the save. When the lock can't be
// taken at all (a filesystem without file locks, a lock file that can't be
// opened), the figure is saved without it, as before there was a lock.
func TestAFailedUsageLockStillSavesButABusyOneSkips(t *testing.T) {
	old := takeUsageLock
	t.Cleanup(func() { takeUsageLock = old })
	seen := time.Unix(1794800000, 0)
	fresh := map[string]UsageFigure{"five_hour": {Label: "5 hours", Used: 0.3, SeenAt: seen}}

	takeUsageLock = func(*Workspace) (*Lock, error) { return nil, errors.New("locks not supported here") }
	w := newWS(t)
	if _, err := w.MergeClaudeUsage(fresh); err != nil {
		t.Fatalf("save with a failed lock: %v", err)
	}
	if got, _ := w.ClaudeUsage(); !got["five_hour"].SeenAt.Equal(seen) {
		t.Errorf("a failed lock dropped the figure: %+v", got)
	}

	takeUsageLock = func(*Workspace) (*Lock, error) { return nil, ErrUsageBusy }
	w = newWS(t)
	if _, err := w.MergeClaudeUsage(fresh); !errors.Is(err, ErrUsageBusy) {
		t.Errorf("save with a busy lock: %v, want ErrUsageBusy", err)
	}
	if got, _ := w.ClaudeUsage(); len(got) != 0 {
		t.Errorf("a busy lock still saved: %+v", got)
	}
}

// Two writers (two goroutines on two Workspace values, as an agent's status
// line and Arbor are) merging at once through the real lock file keep every
// window, and an older figure never replaces a newer one.
func TestTwoUsageWritersThroughTheRealLock(t *testing.T) {
	a := newWS(t)
	b := Open(a.Home())
	t0 := time.Now().Add(-time.Hour).UTC()
	const n = 20
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		for j, w := range []*Workspace{a, b} {
			wg.Add(1)
			go func(w *Workspace, k int) {
				defer wg.Done()
				fresh := map[string]UsageFigure{
					fmt.Sprintf("window-%d", k): {Used: 0.1, SeenAt: t0},
					// the week: the later k, the newer and higher
					"seven_day": {Used: float64(k) / 100, SeenAt: t0.Add(time.Duration(k) * time.Second)},
				}
				if _, err := w.MergeClaudeUsage(fresh); err != nil {
					t.Error(err)
				}
			}(w, 2*i+j)
		}
	}
	wg.Wait()
	got, err := a.ClaudeUsage()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2*n+1 {
		t.Errorf("%d of %d windows kept", len(got), 2*n+1)
	}
	if week := got["seven_day"]; week.Used != float64(2*n-1)/100 {
		t.Errorf("week %v, want the newest %v", week.Used, float64(2*n-1)/100)
	}
}
