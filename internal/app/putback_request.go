package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

// A put-back asked for by another computer (cmd/arbor/attach.go).
//
// The idea in plain words: the laptop opens one of this computer's agents by
// running `arbor attach %12` here, which attaches to the tmux session that
// holds the agent's pane. While this Arbor shows that agent beside itself, the
// pane sits in Arbor's own window, and the laptop would see this whole window:
// the list and the agent. So arbor attach leaves a note in Arbor's home,
// "please put %12 back", and this Arbor, when %12 is the pane it shows, puts
// it back exactly as Esc does (agentsview PutBackRequestMsg). The note holds
// only the pane id and a time. Several Arbor windows share one home, so a note
// is only ever taken by the Arbor that shows that pane (its name carries the
// pane's number); an old one is ignored and removed, like next-request's.
//
// While a reply box, a prompt or the Settings page is open here (waitBusy,
// the rule the jump request follows too), the agent stays: a put-back must
// never cost half-typed text. Arbor then answers in the same note ("busy"),
// so arbor attach stops waiting at once and says why.

const (
	// putBackRequestPrefix and putBackRequestSuffix make the note's name in
	// the Arbor home: putback-request-12.json for the pane %12.
	putBackRequestPrefix = "putback-request-"
	putBackRequestSuffix = ".json"
	// PutBackRequestFreshFor is how old a put-back request may be and still be
	// acted on. arbor attach waits less than this for the answer and removes
	// its request when it stops waiting, so an older one was left by an
	// attach that was cut off (the ssh link dropped).
	PutBackRequestFreshFor = 5 * time.Second
)

// putBackRequest is the note's content.
type putBackRequest struct {
	At   time.Time `json:"at"`
	Pane string    `json:"pane"`
	// Busy is Arbor's answer: something that takes typing is open here, so
	// the agent stays where it is. Arbor never acts on a request it answered.
	Busy bool `json:"busy,omitempty"`
}

// putBackRequestPath is the note for a pane, "" for anything that is not a
// tmux pane id (%12), so nothing else ever becomes part of a file name.
func putBackRequestPath(home, pane string) string {
	if len(pane) < 2 || pane[0] != '%' || strings.Trim(pane[1:], "0123456789") != "" {
		return ""
	}
	return filepath.Join(home, putBackRequestPrefix+pane[1:]+putBackRequestSuffix)
}

// RequestPutBack leaves a put-back request for the pane, private (0600) and
// written whole (a temporary file renamed into place), so a reader never sees
// half of it.
func RequestPutBack(home, pane string, now time.Time) error {
	return writePutBack(home, putBackRequest{At: now, Pane: pane})
}

// writePutBack writes a request (or Arbor's answer to one) whole.
func writePutBack(home string, r putBackRequest) error {
	path := putBackRequestPath(home, r.Pane)
	if path == "" {
		return errors.New("not a tmux pane id: " + r.Pane)
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(home, "putback-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // nothing after a successful rename
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// CancelPutBack removes the pane's request, if it is still there. taken is
// true when it was already gone: an Arbor took it (or it was never written).
func CancelPutBack(home, pane string) (taken bool) {
	path := putBackRequestPath(home, pane)
	if path == "" {
		return false
	}
	return errors.Is(os.Remove(path), os.ErrNotExist)
}

// PutBackBusy reports whether Arbor answered the pane's request with "busy":
// something that takes typing is open there, so it left the agent where it
// is.
func PutBackBusy(home, pane string) bool {
	path := putBackRequestPath(home, pane)
	if path == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var r putBackRequest
	return json.Unmarshal(data, &r) == nil && r.Pane == pane && r.Busy
}

// takePutBackRequest removes the request for this pane and reports whether
// it was a fresh one. An old or damaged one is removed and ignored. The
// removal is what makes it count once. When busy (something that takes
// typing is open), a fresh request is not taken but answered (answered is
// true): it stays, marked busy, for arbor attach to read, and is never acted
// on after.
func takePutBackRequest(home, pane string, now time.Time, busy bool) (take, answered bool) {
	path := putBackRequestPath(home, pane)
	if path == "" {
		return false, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, false
	}
	var r putBackRequest
	ok := json.Unmarshal(data, &r) == nil && r.Pane == pane && freshPutBack(r.At, now)
	switch {
	case ok && r.Busy:
		return false, false // answered already; attach removes it
	case ok && busy:
		r.Busy = true
		return false, writePutBack(home, r) == nil
	}
	if os.Remove(path) != nil {
		return false, false // someone else took it
	}
	return ok, false
}

func freshPutBack(at, now time.Time) bool {
	age := now.Sub(at)
	return age <= PutBackRequestFreshFor && age >= -PutBackRequestFreshFor
}

// sweepPutBackRequests removes the old and damaged requests in the home (an
// attach that was cut off leaves one behind). A fresh one stays: it may be
// for the pane another Arbor window shows.
func sweepPutBackRequests(home string, now time.Time) {
	paths, _ := filepath.Glob(filepath.Join(home, putBackRequestPrefix+"*"+putBackRequestSuffix))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var r putBackRequest
		if json.Unmarshal(data, &r) == nil && freshPutBack(r.At, now) {
			continue
		}
		_ = os.Remove(path)
	}
}

// putBackBusyNote is what Arbor says when it leaves the agent beside itself
// for another computer's request, because something here takes typing.
const putBackBusyNote = "Another computer opened the agent shown here; it stays while you finish what is open"

// putBackLook is the waitTick's look for a put-back request: only for the
// pane this Arbor shows beside itself, and nothing at all while none is
// shown. The put-back itself runs as a message (agentsview
// PutBackRequestMsg), so everything that follows a layout change after a key
// (Arbor's own pane size, the list's share) follows it too.
func (m *Model) putBackLook(now time.Time) tea.Cmd {
	pane := m.agents.ShownPaneID()
	if pane == "" {
		return nil
	}
	take, answered := takePutBackRequest(m.ws.Home(), pane, now, m.waitBusy())
	if answered {
		m.notice = putBackBusyNote
	}
	if !take {
		return nil
	}
	return func() tea.Msg { return agentsview.PutBackRequestMsg{Pane: pane} }
}
