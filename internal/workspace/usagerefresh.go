package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// ErrLockBusy means another Arbor window held a lock in Arbor's home for too
// long.
var ErrLockBusy = errors.New("another Arbor window holds the lock, try again")

// usageRefreshFile is the JSON shape of usage-refresh.json.
type usageRefreshFile struct {
	Last  time.Time `json:"last"`
	Until time.Time `json:"until,omitempty"`
}

// ClaimUsageRefresh is how the autopilot runners of every Arbor window share one usage
// refresh limit: under a lock in Arbor's home it reads when the last refresh
// ran (usage-refresh.json) and, when that is at least every ago (or in the
// future, after the clock stepped back), writes now and answers true: the
// caller runs the refresh. Otherwise it answers false and when the last one
// ran. It also answers false while a pause set by BackOffUsageRefresh runs.
func (w *Workspace) ClaimUsageRefresh(now time.Time, every time.Duration) (bool, time.Time, error) {
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return false, time.Time{}, err
	}
	lock, err := flockWait(filepath.Join(w.home, "usage-refresh.lock"))
	if err != nil {
		return false, time.Time{}, err
	}
	defer lock.Release()
	path := filepath.Join(w.home, "usage-refresh.json")
	var f usageRefreshFile
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &f) // a damaged file counts as no refresh yet
	}
	if now.Before(f.Until) {
		return false, f.Last, nil
	}
	if !f.Last.IsZero() && now.Sub(f.Last) < every && !f.Last.After(now.Add(time.Minute)) {
		return false, f.Last, nil
	}
	if err := writeJSON(path, usageRefreshFile{Last: now.UTC()}); err != nil {
		return false, f.Last, err
	}
	return true, now, nil
}

func (w *Workspace) BackOffUsageRefresh(until time.Time) error {
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return err
	}
	lock, err := flockWait(filepath.Join(w.home, "usage-refresh.lock"))
	if err != nil {
		return err
	}
	defer lock.Release()
	path := filepath.Join(w.home, "usage-refresh.json")
	var f usageRefreshFile
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &f)
	}
	f.Until = until.UTC()
	return writeJSON(path, f)
}

func (w *Workspace) ClearUsageRefreshBackoff() error {
	lock, err := flockWait(filepath.Join(w.home, "usage-refresh.lock"))
	if err != nil {
		return err
	}
	defer lock.Release()
	path := filepath.Join(w.home, "usage-refresh.json")
	var f usageRefreshFile
	if data, err := os.ReadFile(path); err != nil || json.Unmarshal(data, &f) != nil || f.Until.IsZero() {
		return nil
	}
	f.Until = time.Time{}
	return writeJSON(path, f)
}

// flockWait takes an exclusive lock on the file at path, waiting up to three
// seconds for another holder.
func flockWait(path string) (*Lock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return &Lock{file: f}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, fmt.Errorf("lock %s: %w", path, err)
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, ErrLockBusy
		}
		time.Sleep(5 * time.Millisecond)
	}
}
