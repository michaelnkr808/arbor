package autopilot

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// Store is the autopilot's file under Arbor's home, and its two locks.
type Store struct {
	Home string
}

// ErrActive means an autopilot already runs: one at a time.
var ErrActive = errors.New("an autopilot already runs")

// ErrRunnerHeld means another Arbor window watches the autopilot.
var ErrRunnerHeld = errors.New("another Arbor window runs the autopilot")

// errNoWrite, returned by a Change function, leaves the file as it was.
var errNoWrite = errors.New("nothing to write")

const (
	fileName   = "autopilot.json"
	lockName   = "autopilot.lock"
	runnerName = "autopilot-runner.lock"
	fileMode   = 0o600
	dirMode    = 0o700
)

func (s Store) path(name string) string { return filepath.Join(s.Home, name) }

// Load reads the saved run. No file is the zero State (no autopilot). A file
// that can't be read is an error, and is never written over.
func (s Store) Load() (State, error) {
	var st State
	if s.Home == "" {
		return st, errors.New("no Arbor home")
	}
	data, err := os.ReadFile(s.path(fileName))
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}, fmt.Errorf("%s is damaged: %w", s.path(fileName), err)
	}
	return st, nil
}

// Change reads the run, lets fn change it and writes it back, all under the
// change lock, so two windows never lose each other's change. fn returning
// errNoWrite leaves the file alone; any other error is returned. The result
// is the run as saved (or as read, when nothing was written).
func (s Store) Change(fn func(*State) error) (State, error) {
	unlock, err := s.lock()
	if err != nil {
		return State{}, err
	}
	defer unlock()
	st, err := s.Load()
	if err != nil {
		return State{}, err
	}
	before := st
	if err := fn(&st); err != nil {
		if errors.Is(err, errNoWrite) {
			return before, nil
		}
		return before, err
	}
	if err := s.write(st); err != nil {
		return before, err
	}
	return st, nil
}

// write saves the run atomically: a temporary file, then a rename.
func (s Store) write(st State) error {
	if err := os.MkdirAll(s.Home, dirMode); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Home, fileName+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Chmod(fileMode); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, s.path(fileName)); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// lockWait is how long the change lock is waited for.
const lockWait = 10 * time.Second

// lock takes the change lock, waiting a little for another window that holds
// it for one change.
func (s Store) lock() (func(), error) {
	f, err := s.open(lockName)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(lockWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			f.Close()
			return nil, fmt.Errorf("lock %s: %w", s.path(lockName), err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (s Store) open(name string) (*os.File, error) {
	if s.Home == "" {
		return nil, errors.New("no Arbor home")
	}
	if err := os.MkdirAll(s.Home, dirMode); err != nil {
		return nil, err
	}
	return os.OpenFile(s.path(name), os.O_CREATE|os.O_RDWR, fileMode)
}

// RunnerLock is the runner lock: while a window holds it, only that window
// watches and nudges. The operating system drops it when the process ends.
type RunnerLock struct{ f *os.File }

// Release gives the lock back; safe on nil and twice.
func (l *RunnerLock) Release() {
	if l == nil || l.f == nil {
		return
	}
	l.f.Close()
	l.f = nil
}

// ClaimRunner takes the runner lock without waiting; ErrRunnerHeld when
// another handle (in this process or another) has it.
func (s Store) ClaimRunner() (*RunnerLock, error) {
	f, err := s.open(runnerName)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrRunnerHeld
		}
		return nil, err
	}
	return &RunnerLock{f: f}, nil
}

// Start saves a new run: st with a new run id, in the briefing phase. It
// refuses while another run is active.
func (s Store) Start(st State, now time.Time) (State, error) {
	return s.Change(func(cur *State) error {
		if cur.Active() {
			return ErrActive
		}
		st.Run = strconv.FormatInt(now.UnixNano(), 36)
		st.Phase, st.Started = PhaseBriefing, now
		st.SpendLog = recentSpends(append(cur.SpendLog, st.SpendLog...), now)
		*cur = st
		return nil
	})
}

// Off stops the run: it is stopping, and the window that runs it ends it on
// its next round, with one wrap-up message when the brief got typed (also a
// brief that was going in as off came) and none when it did not. That window
// writes the one stop line of the daily log. A run already stopping is left
// as it is.
func (s Store) Off(now time.Time) (State, error) {
	return s.Change(func(cur *State) error {
		switch cur.Phase {
		case PhaseBriefing, PhaseOn:
			cur.Phase, cur.StopAt, cur.StopWhy, cur.Pause = PhaseStopping, now, offWhy, false
		case PhaseStopping, PhaseNone, PhaseEnded:
			return errNoWrite
		}
		return nil
	})
}
