package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Claude Code reports how full its usage windows are only inside a turn (the
// 5-hour window and the weekly one). Arbor keeps the last good figure of each
// window in <home>/claude_usage.json, with the time it was seen, so Home can
// still show it after a restart ("week 42%, 3 h ago") instead of "no figure".
// It is one file for every project: a subscription belongs to the person.
//
// Several processes write it: every agent's status line (internal/usagehook),
// Arbor's own usage turn and the autopilot's usage refresh. Each save is a read,
// a merge and a write under one file lock (claude_usage.lock, next to the
// file), so a newer figure another process saved meanwhile is never replaced
// by an older, lower one.

// UsageFigure is one saved window.
type UsageFigure struct {
	Label    string    `json:"label"`     // "5 hours", "week"
	Used     float64   `json:"used"`      // 0 to 1
	ResetsAt time.Time `json:"resets_at"` // zero when unknown
	SeenAt   time.Time `json:"seen_at"`   // when Arbor saw this figure
}

func (w *Workspace) claudeUsagePath() string {
	return filepath.Join(w.home, "claude_usage.json")
}

// usageLockWait is how long a save waits for the lock before it gives up (a
// skipped save only costs this one figure; the next one saves again).
const usageLockWait = 2 * time.Second

// ErrUsageBusy means another save held claude_usage.lock for longer than
// usageLockWait.
var ErrUsageBusy = errors.New("claude_usage.json is being saved by another status line")

// takeUsageLock takes claude_usage.lock; a test can swap in one that fails.
var takeUsageLock = func(w *Workspace) (*Lock, error) {
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return nil, err
	}
	return flockFor(filepath.Join(w.home, "claude_usage.lock"), usageLockWait, ErrUsageBusy)
}

// lockUsage takes the usage lock for one save. Only a lock another save holds
// stops the save (ErrUsageBusy). When the lock can't be taken at all (a
// filesystem without file locks, a lock file that can't be opened), the save
// goes on without it, as before there was a lock: release is then a no-op.
func (w *Workspace) lockUsage() (release func(), err error) {
	lock, err := takeUsageLock(w)
	switch {
	case errors.Is(err, ErrUsageBusy):
		return nil, err
	case err != nil:
		return func() {}, nil
	}
	return lock.Release, nil
}

// ClaudeUsage reads the saved windows, keyed by Claude Code's own window name
// ("five_hour", "seven_day"). A missing file is no windows and no error.
func (w *Workspace) ClaudeUsage() (map[string]UsageFigure, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	figures := map[string]UsageFigure{}
	if _, err := readJSON(w.claudeUsagePath(), &figures); err != nil {
		return map[string]UsageFigure{}, err
	}
	if figures == nil {
		figures = map[string]UsageFigure{} // a file holding "null"
	}
	return figures, nil
}

// SaveClaudeUsage replaces the saved windows, under the usage lock. The write
// goes through a temporary file and a rename, so a crash never leaves half a
// file. A writer of new figures uses MergeClaudeUsage instead.
func (w *Workspace) SaveClaudeUsage(figures map[string]UsageFigure) error {
	release, err := w.lockUsage()
	if err != nil {
		return err
	}
	defer release()
	w.mu.Lock()
	defer w.mu.Unlock()
	return writeJSON(w.claudeUsagePath(), figures)
}

// MergeClaudeUsage saves fresh figures and returns every window the file
// holds then. Under the usage lock it reads the saved windows, replaces a
// window only with a figure at least as new (a saved one stamped more than a
// minute in the future is not newer: the clock stepped back, and it would hold
// every new figure off), keeps the windows fresh does not have, and writes
// them back. A damaged file is replaced. When another save holds the lock past
// usageLockWait, nothing is written and the error is ErrUsageBusy.
func (w *Workspace) MergeClaudeUsage(fresh map[string]UsageFigure) (map[string]UsageFigure, error) {
	release, err := w.lockUsage()
	if err != nil {
		return nil, err
	}
	defer release()
	saved, _ := w.ClaudeUsage() // a damaged file is replaced
	now := time.Now()
	for key, f := range fresh {
		if old, ok := saved[key]; ok && old.SeenAt.After(f.SeenAt) && !old.SeenAt.After(now.Add(time.Minute)) {
			continue // never write over a newer figure
		}
		saved[key] = f
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return saved, writeJSON(w.claudeUsagePath(), saved)
}
