package arbormcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

var LockWait = 3 * time.Second

const (
	StateFile     = "mcp-state.json"
	stateLockFile = "mcp-state.lock"
	refusedEvery  = time.Minute
)

type state struct {
	Sends   map[string][]int64 `json:"sends,omitempty"`
	Refused map[string]int64   `json:"refused_logged,omitempty"`
}

func (s *server) changeState(f func(*state) error) error {
	if s.c.Workspace == nil {
		return errors.New("this server was started without Arbor's home")
	}
	home := s.c.Workspace.Home()
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	lock, err := os.OpenFile(filepath.Join(home, stateLockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := flockWithin(lock, LockWait); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	path := filepath.Join(home, StateFile)
	var st state
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	default:
		if err := json.Unmarshal(data, &st); err != nil {
			st = state{}
			aside := fmt.Sprintf("%s.damaged-%d", path, time.Now().UnixNano())
			if rerr := os.Rename(path, aside); rerr != nil {
				return rerr
			}
		}
	}
	if st.Sends == nil {
		st.Sends = map[string][]int64{}
	}
	if st.Refused == nil {
		st.Refused = map[string]int64{}
	}
	if err := f(&st); err != nil {
		return err
	}
	out, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return writeAtomic(path, out)
}

func sendKey(who caller) string { return who.Project.ID + "/" + who.Name }

func (s *server) takeSend(who caller) (int64, error) {
	now := s.c.Now()
	at := now.UnixNano()
	err := s.changeState(func(st *state) error {
		longest := time.Duration(0)
		for _, l := range s.c.SendLimits {
			longest = max(longest, l.Per)
		}
		var kept []int64
		for _, t := range st.Sends[sendKey(who)] {
			if now.Sub(time.Unix(0, t)) < longest {
				kept = append(kept, t)
			}
		}
		for _, l := range s.c.SendLimits {
			n := 0
			for _, t := range kept {
				if now.Sub(time.Unix(0, t)) < l.Per {
					n++
				}
			}
			if n >= l.N {
				return fmt.Errorf("too many messages: at most %d in %s; nothing was sent, try again later", l.N, l.Per)
			}
		}
		st.Sends[sendKey(who)] = append(kept, at)
		for k, ts := range st.Sends {
			if len(ts) == 0 || now.Sub(time.Unix(0, ts[len(ts)-1])) >= longest {
				delete(st.Sends, k)
			}
		}
		return nil
	})
	return at, err
}

func (s *server) giveBackSend(who caller, at int64) {
	_ = s.changeState(func(st *state) error {
		ts := st.Sends[sendKey(who)]
		for i := len(ts) - 1; i >= 0; i-- {
			if ts[i] == at {
				st.Sends[sendKey(who)] = append(ts[:i:i], ts[i+1:]...)
				break
			}
		}
		return nil
	})
}

func (s *server) firstRefusalThisMinute() bool {
	now := s.c.Now()
	first := false
	_ = s.changeState(func(st *state) error {
		key := "pane " + s.c.Pane
		if last, ok := st.Refused[key]; ok && now.Sub(time.Unix(0, last)) < refusedEvery {
			return nil
		}
		first = true
		st.Refused[key] = now.UnixNano()
		for k, t := range st.Refused {
			if now.Sub(time.Unix(0, t)) >= refusedEvery {
				delete(st.Refused, k)
			}
		}
		st.Refused[key] = now.UnixNano()
		return nil
	})
	return first
}

func flockWithin(f *os.File, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		if time.Now().After(deadline) {
			return errors.New("Arbor's send counts are busy; try again")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
