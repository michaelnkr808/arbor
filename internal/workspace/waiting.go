package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// The two small files behind `arbor waiting` and `arbor next` (cmd/arbor).
//
// The idea in plain words: the running Arbor leaves a note in its home saying
// how many agents need you right now, so a tmux status line can show it
// without asking Arbor, tmux or any model. `arbor next` leaves a second note,
// "please jump to the next one", which the running Arbor picks up within a
// fraction of a second. Neither note holds anything but numbers and times.

const (
	// WaitingFile is the status note's name in the Arbor home.
	WaitingFile = "waiting.json"
	// NextRequestFile is the jump request's name in the Arbor home.
	NextRequestFile = "next-request.json"
	// WaitingFreshFor is how old the status note may be and still count as
	// "Arbor is running". Arbor rewrites it every few seconds.
	WaitingFreshFor = 20 * time.Second
	// NextRequestFreshFor is how old a jump request may be and still be
	// acted on: an old one was left while Arbor was not running.
	NextRequestFreshFor = 10 * time.Second
)

// Waiting is the status note: who needs the owner, as the running Arbor saw
// it at WrittenAt.
type Waiting struct {
	WrittenAt time.Time `json:"written_at"`
	Need      int       `json:"need"`           // agents that need you (the "needs you" section, local agents only)
	Asked     int       `json:"asked"`          // local agents that only look like they asked a question (the guess W also visits)
	Working   int       `json:"working"`        // agents that are working
	Pane      string    `json:"pane,omitempty"` // the tmux pane Arbor runs in ("" outside tmux), so next can find its window
}

// WriteWaiting saves the status note, atomically and private (0600).
func WriteWaiting(home string, w Waiting) error {
	data, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return writeFileAtomicMode(filepath.Join(home, WaitingFile), append(data, '\n'), fileMode)
}

// ClearWaiting removes the status note (Arbor quit cleanly). A missing note is
// not an error.
func ClearWaiting(home string) error {
	err := os.Remove(filepath.Join(home, WaitingFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// ReadWaiting reads the status note. ok is false when it is missing, damaged
// or older than WaitingFreshFor at now: Arbor is not running.
func ReadWaiting(home string, now time.Time) (w Waiting, ok bool) {
	data, err := os.ReadFile(filepath.Join(home, WaitingFile))
	if err != nil || json.Unmarshal(data, &w) != nil {
		return Waiting{}, false
	}
	age := now.Sub(w.WrittenAt)
	if age > WaitingFreshFor || age < -WaitingFreshFor || w.Need < 0 || w.Asked < 0 || w.Working < 0 {
		return Waiting{}, false
	}
	return w, true
}

// nextRequest is the jump request's content: only when it was made.
type nextRequest struct {
	At time.Time `json:"at"`
}

// RequestNext leaves a jump request for the running Arbor.
func RequestNext(home string, now time.Time) error {
	data, err := json.Marshal(nextRequest{At: now})
	if err != nil {
		return err
	}
	return writeFileAtomicMode(filepath.Join(home, NextRequestFile), append(data, '\n'), fileMode)
}

// TakeNextRequest removes a waiting jump request and reports whether there was
// a fresh one. An old or damaged one is removed and ignored. The removal is
// what makes it count once.
func TakeNextRequest(home string, now time.Time) bool {
	path := filepath.Join(home, NextRequestFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	if os.Remove(path) != nil {
		return false // someone else took it
	}
	var r nextRequest
	if json.Unmarshal(data, &r) != nil {
		return false
	}
	age := now.Sub(r.At)
	return age <= NextRequestFreshFor && age >= -NextRequestFreshFor
}
