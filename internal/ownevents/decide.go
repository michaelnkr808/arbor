package ownevents

import (
	"errors"
	"os"
	"time"
)

type State string

const (
	Working State = "working"
	Asking  State = "asking"
	Idle    State = "idle"
)

const (
	NoEvent      = "it has reported no event yet"
	NotReadable  = "its own events can't be read"
	ProcessGone  = "the process that reported is gone"
	NoSession    = "Arbor can't tell which session is on show"
	OtherSession = "the last event is about another session"
	OnlyOnScreen = "its screen shows something it never reports"
)

type Seen struct {
	Session    string
	Runs       func(pid int) bool
	ScreenOnly bool
}

type Said struct {
	State      State
	At         time.Time
	Failed     bool
	Stopped    bool
	OwnCommand bool
}

func Decide(l Log, err error, seen Seen) (said Said, screen string) {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return Said{}, NoEvent
	case err != nil:
		return Said{}, NotReadable
	case !l.begun:
		return Said{}, NoEvent
	case seen.Runs == nil || !seen.Runs(l.PID):
		return Said{}, ProcessGone
	case seen.ScreenOnly:
		return Said{}, OnlyOnScreen
	case l.last == "":
		return Said{}, NoEvent
	case seen.Session == "":
		return Said{}, NoSession
	case !l.inFamily(l.last, seen.Session):
		return Said{}, OtherSession
	}
	if at, asks := l.firstAsk(seen.Session); asks {
		return Said{State: Asking, At: at}, ""
	}
	s := l.sessions[seen.Session]
	if s == nil {
		return Said{}, NoEvent
	}
	if s.turn == Started {
		return Said{State: Working, At: s.turnAt}, ""
	}
	if at, runs := earliest(s.commands); runs {
		return Said{State: Working, At: at, OwnCommand: true}, ""
	}
	if s.turn == "" {
		return Said{}, NoEvent
	}
	return Said{State: Idle, At: s.turnAt, Failed: s.turn == Failed, Stopped: s.turn == Stopped}, ""
}

func (l Log) firstAsk(of string) (at time.Time, asks bool) {
	for id, s := range l.sessions {
		if first, open := earliest(s.asks); open && l.inFamily(id, of) && (!asks || first.Before(at)) {
			at, asks = first, true
		}
	}
	return at, asks
}

func earliest(open map[string]time.Time) (at time.Time, found bool) {
	for _, t := range open {
		if !found || t.Before(at) {
			at, found = t, true
		}
	}
	return at, found
}
