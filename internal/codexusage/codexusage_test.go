package codexusage

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
)

// These tests use a fake Host, so they never build the whole program.

// fakeHost is the shell as the Codex usage read sees it.
type fakeHost struct {
	login    CodexLogin
	codexUse CodexUsage
	view     common.ViewKind
	askCheck int
}

func newHost() *fakeHost { return &fakeHost{view: common.ViewAgents} }

func (h *fakeHost) CurrentView() common.ViewKind { return h.view }
func (h *fakeHost) CodexUsage() *CodexUsage      { return &h.codexUse }
func (h *fakeHost) CodexLogin() CodexLogin       { return h.login }
func (h *fakeHost) AskCodexCheck() tea.Cmd       { h.askCheck++; return nil }

func TestCodexUsageCmdOnlyRunsOnTheOneScreenAndOnlyWhenDue(t *testing.T) {
	oldLimits, oldPath := CodexLimits, CodexOnPath
	defer func() { CodexLimits, CodexOnPath = oldLimits, oldPath }()
	calls := 0
	CodexLimits = func(context.Context) (codexcli.Limits, error) { calls++; return codexcli.Limits{}, nil }
	CodexOnPath = func() bool { return true }

	h := newHost()
	h.login = CodexLogin{Known: true}
	u := h.CodexUsage()

	h.view = common.ViewSettings
	if u.Cmd(h) != nil {
		t.Error("no read outside the one screen")
	}
	h.view = common.ViewAgents
	cmd := u.Cmd(h)
	if cmd == nil || !u.Busy {
		t.Fatal("a read should start on the one screen")
	}
	if u.Cmd(h) != nil {
		t.Error("no second read while one runs")
	}
	u.Handle(cmd().(CodexUsageMsg))
	if calls != 1 || u.Cmd(h) != nil {
		t.Errorf("calls %d; a fresh figure needs no new read", calls)
	}
	u.At = time.Now().Add(-CodexUsageEvery - time.Second)
	if u.Cmd(h) == nil {
		t.Error("an old figure should be read again")
	}
	u.Stop()
	u.Busy, u.At = false, time.Time{}
	if u.Cmd(h) != nil {
		t.Error("no read after Stop")
	}
}

func TestCodexUsageCmdAsksForTheLoginCheckOnce(t *testing.T) {
	oldPath := CodexOnPath
	defer func() { CodexOnPath = oldPath }()
	CodexOnPath = func() bool { return true }

	h := newHost()
	h.login = CodexLogin{} // the check has not answered
	u := h.CodexUsage()
	u.Cmd(h)
	u.Cmd(h)
	if h.askCheck != 1 {
		t.Errorf("asked %d times, want once", h.askCheck)
	}
	// When Codex is the chosen provider the start-up check already runs.
	h2 := newHost()
	h2.login = CodexLogin{Chosen: true}
	h2.CodexUsage().Cmd(h2)
	if h2.askCheck != 0 {
		t.Error("the chosen provider's check runs at start-up")
	}
}

func TestHandleKeepsFiguresWhenAReadFails(t *testing.T) {
	var u CodexUsage
	l := codexcli.Limits{Primary: &codexcli.Window{UsedPercent: 4, Minutes: 300}}
	u.Handle(CodexUsageMsg{Limits: l})
	if u.Limits == nil || u.Why != "" || u.Wait != CodexUsageEvery {
		t.Fatalf("after a good read: %+v", u)
	}
	u.Handle(CodexUsageMsg{Err: errors.New("codex app-server timed out")})
	if u.Limits == nil || u.Why != "timed out" || u.Wait != CodexUsageBackoff {
		t.Errorf("after a bad read: %+v", u)
	}
	u.Handle(CodexUsageMsg{Err: codexcli.ErrNotInstalled})
	if u.Wait != CodexUsageEvery {
		t.Errorf("not installed is a cheap check, so no long pause: %v", u.Wait)
	}
}
