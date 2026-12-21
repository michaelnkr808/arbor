package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
)

const (
	remoteStartPrefix = "act-start-"
	remoteStartAsked  = ".json"
	remoteStartTaken  = ".taken"
	remoteStartSaid   = ".answer"
	RemoteStartFresh  = 6 * time.Second
	RemoteStartPickup = 8 * time.Second
	RemoteStartWait   = 38 * time.Second
	remoteStartLeft   = 2 * time.Minute
	remoteChoicesRead = 30 * time.Second
)

type remoteStartRequest struct {
	At      time.Time `json:"at"`
	Act     string    `json:"act"`
	Row     string    `json:"row"`
	Token   string    `json:"token"`
	Program string    `json:"program,omitempty"`
	Model   string    `json:"model,omitempty"`
	Effort  string    `json:"effort,omitempty"`
}

type remoteStartAnswer struct {
	Token string                    `json:"token"`
	Done  bool                      `json:"done"`
	Final bool                      `json:"final"`
	Said  string                    `json:"said"`
	Start *machines.ActStartChoices `json:"start,omitempty"`
}

func validStartToken(token string) bool {
	return len(token) >= 16 && len(token) <= 64 && strings.Trim(token, "0123456789abcdef") == ""
}

func remoteStartPath(home, token, suffix string) string {
	if !validStartToken(token) {
		return ""
	}
	return filepath.Join(home, remoteStartPrefix+token+suffix)
}

func RequestRemoteStart(home string, req machines.ActRequest, token string, now time.Time) error {
	path := remoteStartPath(home, token, remoteStartAsked)
	if path == "" {
		return errors.New("not a request token: " + token)
	}
	if req.Act != machines.ActChoices && req.Act != machines.ActStart {
		return errors.New("not a start: " + req.Act)
	}
	os.Remove(remoteStartPath(home, token, remoteStartSaid))
	return writeWhole(path, remoteStartRequest{At: now, Act: req.Act, Row: req.ID, Token: token, Program: req.Program, Model: req.Model, Effort: req.Effort})
}

func RemoteStartAnswer(home, token string) (res machines.ActResult, final, answered bool) {
	path := remoteStartPath(home, token, remoteStartSaid)
	if path == "" {
		return machines.ActResult{}, false, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return machines.ActResult{}, false, false
	}
	var a remoteStartAnswer
	if json.Unmarshal(data, &a) != nil || a.Token != token || a.Said == "" {
		return machines.ActResult{}, false, false
	}
	return machines.ActResult{Done: a.Done, Said: a.Said, Start: a.Start}, a.Final, true
}

func DropRemoteStart(home, token string) {
	for _, suffix := range []string{remoteStartAsked, remoteStartSaid} {
		if path := remoteStartPath(home, token, suffix); path != "" {
			os.Remove(path)
		}
	}
}

func remoteStartWaiting(home string) bool {
	found, _ := filepath.Glob(filepath.Join(home, remoteStartPrefix+"*"+remoteStartAsked))
	return len(found) > 0
}

func sweepRemoteStarts(home string, now time.Time) {
	found, _ := filepath.Glob(filepath.Join(home, remoteStartPrefix+"*"+remoteStartSaid))
	for _, path := range found {
		if st, err := os.Stat(path); err == nil && now.Sub(st.ModTime()) > remoteStartLeft {
			os.Remove(path)
		}
	}
}

func (m *Model) remoteStartLook(now time.Time) tea.Cmd {
	home := m.ws.Home()
	found, _ := filepath.Glob(filepath.Join(home, remoteStartPrefix+"*"+remoteStartAsked))
	for _, path := range found {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var r remoteStartRequest
		if json.Unmarshal(data, &r) != nil || remoteStartPath(home, r.Token, remoteStartAsked) != path || now.Sub(r.At) > RemoteStartFresh || r.At.Sub(now) > RemoteStartFresh {
			os.Remove(path)
			continue
		}
		taken := remoteStartPath(home, r.Token, remoteStartTaken+"-"+strconv.Itoa(os.Getpid()))
		if os.Rename(path, taken) != nil {
			continue
		}
		os.Remove(taken)
		return m.remoteStartRun(home, r, now)
	}
	return nil
}

func (m *Model) remoteStartRun(home string, r remoteStartRequest, now time.Time) tea.Cmd {
	path := remoteStartPath(home, r.Token, remoteStartSaid)
	answer := func(done, final bool, said string, start *machines.ActStartChoices) {
		_ = writeWhole(path, remoteStartAnswer{Token: r.Token, Done: done, Final: final, Said: common.CleanLine(said, 300), Start: start})
	}
	if now.Sub(r.At) >= RemoteStartPickup {
		return nil
	}
	switch r.Act {
	case machines.ActChoices:
		fill, why := m.agents.RemoteStartChoices(r.Row)
		if why != "" {
			answer(false, true, why, nil)
			return nil
		}
		answer(true, false, "reading what can start there", nil)
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), remoteChoicesRead)
			defer cancel()
			c := fill(ctx)
			answer(true, true, "what can start in "+c.Project, &c)
			return nil
		}
	case machines.ActStart:
		switch {
		case m.waitBusy() || m.remote.open():
			answer(false, true, "someone at that computer is in the middle of typing something in Arbor; try again in a moment", nil)
			return nil
		case m.hold.elsewhere:
			answer(false, true, "the project is held by another Arbor window there; try again once it is free", nil)
			return nil
		}
		settled := false
		cmd := m.agents.RemoteStart(r.Row, r.Program, r.Model, r.Effort, func(done bool, said string) {
			settled = true
			answer(done, true, said, nil)
		})
		if !settled {
			answer(true, false, "starting it there; it shows up under that computer's heading once it is up", nil)
		}
		return cmd
	}
	answer(false, true, "that is not a start", nil)
	return nil
}
