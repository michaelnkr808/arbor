package workspace

import (
	"errors"
	"path/filepath"
	"time"
)

const (
	AlertedFile = "alerted.json"
	alertedLock = "alerted.lock"
	alertedKeep = 30 * 24 * time.Hour
)

var ErrAlertedBusy = errors.New("another Arbor window is busy with " + AlertedFile)

type Alerted struct {
	Began int64     `json:"began,omitempty"`
	Pane  string    `json:"pane,omitempty"`
	PID   int       `json:"pid,omitempty"`
	At    time.Time `json:"at"`
}

func (a Alerted) Same(wait Alerted) bool {
	if a.PID > 0 && wait.PID > 0 {
		return a.Pane == wait.Pane && a.PID == wait.PID
	}
	return a.Began == wait.Began
}

func (a Alerted) Told(wait Alerted) bool {
	return a.Same(wait) || a.PID == 0 && wait.PID > 0 && wait.Began <= a.At.Unix()
}

type alertedFile struct {
	Waits map[string]Alerted `json:"waits"`
}

func (w *Workspace) Alerted() (map[string]Alerted, error) {
	var f alertedFile
	if _, err := readJSON(filepath.Join(w.home, AlertedFile), &f); err != nil {
		return nil, err
	}
	return f.Waits, nil
}

func (w *Workspace) UpdateAlerted(now time.Time, change func(map[string]Alerted)) error {
	lock, err := w.lockHomeFileNow(alertedLock, ErrAlertedBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	waits, err := w.Alerted()
	if err != nil || waits == nil {
		waits = map[string]Alerted{}
	}
	change(waits)
	for key, a := range waits {
		if now.Sub(a.At) > alertedKeep {
			delete(waits, key)
		}
	}
	return writeJSON(filepath.Join(w.home, AlertedFile), alertedFile{Waits: waits})
}
