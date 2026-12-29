package ownevents

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type Event string

const (
	Begin    Event = "begin"
	Over     Event = "over"
	Made     Event = "made"
	Started  Event = "started"
	Finished Event = "finished"
	Failed   Event = "failed"
	Stopped  Event = "stopped"
	Asked    Event = "asked"
	Answered Event = "answered"
)

const (
	version   = 1
	maxFile   = 256 << 10
	maxFamily = 64
)

var (
	ErrDamaged = errors.New("the file of its own events is damaged")
	plain      = regexp.MustCompile("^[A-Za-z0-9_-]{1,80}$")
)

type line struct {
	Version int    `json:"v"`
	PID     int    `json:"pid"`
	At      int64  `json:"at"`
	Event   Event  `json:"event"`
	Session string `json:"session"`
	Parent  string `json:"parent"`
	ID      string `json:"id"`
}

type session struct {
	turn     Event
	goesOnAt time.Time
	asks     map[string]bool
	ends     []common.TurnEnd
}

type Log struct {
	PID      int
	begun    bool
	last     string
	sessions map[string]*session
	parents  map[string]string
}

func Read(path string) (Log, error) {
	if info, err := os.Lstat(path); err != nil {
		return Log{}, err
	} else if !info.Mode().IsRegular() {
		return Log{}, workspace.ErrNotPlainFile
	}
	f, info, err := workspace.OpenRegular(path)
	if err != nil {
		return Log{}, err
	}
	defer f.Close()
	if info.Size() > maxFile {
		return Log{}, ErrDamaged
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return Log{}, err
	}
	if len(data) > maxFile {
		return Log{}, ErrDamaged
	}
	return Parse(data)
}

func Parse(data []byte) (Log, error) {
	var l Log
	whole := data[:bytes.LastIndexByte(data, '\n')+1]
	for text := range bytes.Lines(whole) {
		var n line
		if json.Unmarshal(text, &n) != nil || !l.take(n) {
			return Log{}, ErrDamaged
		}
	}
	return l, nil
}

func (l *Log) take(n line) bool {
	if n.Version != version || n.PID <= 1 || l.PID == 0 && n.Event != Begin || l.PID != 0 && n.PID != l.PID {
		return false
	}
	switch n.Event {
	case Begin:
		*l = Log{PID: n.PID, begun: true, sessions: map[string]*session{}, parents: map[string]string{}}
		return true
	case Over:
		*l = Log{PID: n.PID}
		return true
	case Made, Started, Finished, Failed, Stopped, Asked, Answered:
	default:
		return false
	}
	if !l.begun || !plain.MatchString(n.Session) {
		return false
	}
	l.last = n.Session
	s, at := l.sessions[n.Session], time.UnixMilli(n.At)
	if s == nil {
		s = &session{asks: map[string]bool{}}
		l.sessions[n.Session] = s
	}
	switch n.Event {
	case Made:
		if n.Parent == "" {
			return true
		}
		l.parents[n.Session] = n.Parent
		return plain.MatchString(n.Parent)
	case Started, Finished, Failed, Stopped:
		again := s.turn == n.Event && s.goesOnAt.Equal(at)
		s.turn, s.goesOnAt = n.Event, at
		if n.Event != Started && !again {
			s.ends = append(s.ends, common.TurnEnd{At: at, Failed: n.Event == Failed, Stopped: n.Event == Stopped, HelperWorks: l.helperWorks(n.Session, at)})
		}
		clear(s.asks)
		return true
	case Asked:
		s.asks[n.ID] = true
	case Answered:
		delete(s.asks, n.ID)
		if at.After(s.goesOnAt) {
			s.goesOnAt = at
		}
	case Begin, Over:
	}
	return plain.MatchString(n.ID)
}

func (l Log) inFamily(id, of string) bool {
	for range maxFamily {
		if id == of {
			return true
		}
		parent, ok := l.parents[id]
		if !ok {
			return false
		}
		id = parent
	}
	return false
}
