package ownevents

import (
	"errors"
	"os"
	"time"
)

const helperCounts = 30 * time.Minute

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
	Now        time.Time
	Runs       func(pid int) bool
	ScreenOnly bool
}

type Said struct {
	State      State
	Failed     bool
	SecondLook bool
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
	working, ranOut := false, false
	for id, s := range l.sessions {
		if !l.inFamily(id, seen.Session) {
			continue
		}
		if len(s.asks) > 0 {
			return Said{State: Asking}, ""
		}
		if s.turn == Started {
			counts := id == seen.Session || s.helperCounts(seen.Now)
			working, ranOut = working || counts, ranOut || !counts
		}
	}
	if working {
		return Said{State: Working}, ""
	}
	s := l.sessions[seen.Session]
	if s == nil || s.turn == "" {
		return Said{}, NoEvent
	}
	return Said{State: Idle, Failed: s.turn == Failed, SecondLook: ranOut || l.last != seen.Session}, ""
}

func (s *session) helperCounts(now time.Time) bool {
	return !s.goesOnAt.After(now) && now.Sub(s.goesOnAt) < helperCounts
}
