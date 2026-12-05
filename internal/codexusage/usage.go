package codexusage

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file reads Codex's usage windows for the one screen's usage figure.
//
// The idea in plain words: the subscriptions have a usage window ("week: 42%
// used") and the owner wants to see how close they are without opening each
// tool. Arbor only shows what the programs themselves print. Codex can be
// asked: its app server answers account/rateLimits/read with no turn spent,
// but only for an owner whose Codex has been found
// logged in (a user who never touches Codex never starts a codex process).

const (
	// CodexUsageEvery is the least time between two Codex reads while the one
	// screen shows. A read starts a short-lived codex process.
	CodexUsageEvery = 2 * time.Minute
	// CodexUsageBackoff is the pause after a read that failed (other than
	// "codex is not installed", which is only a cheap PATH lookup).
	CodexUsageBackoff = 10 * time.Minute
	// codexUsageTimeout limits one read.
	codexUsageTimeout = 15 * time.Second
)

// CodexLimits reads Codex's rate-limit windows. A variable so tests can replace
// it (TestMain turns it into "not found" so no test starts a real codex).
var CodexLimits = func(ctx context.Context) (codexcli.Limits, error) {
	return codexcli.New().Limits(ctx)
}

// CodexOnPath reports whether the codex program can be found. A variable so
// tests can replace it; TestMain says no.
var CodexOnPath = func() bool {
	_, err := exec.LookPath("codex")
	return err == nil
}

// CodexUsage is what Arbor knows about Codex's windows.
type CodexUsage struct {
	Busy bool // a read is running

	PathKnown  bool // Installed has been looked up (once, the PATH does not change)
	Installed  bool // codex is on PATH
	CheckAsked bool // the check was asked for the login check once this run
	At         time.Time
	ReadAt     time.Time        // when Limits was read; zero if unknown
	Wait       time.Duration    // how long after At the next read may start
	Limits     *codexcli.Limits // the newest read that worked; kept when a later one fails
	Why        string           // why the newest read failed; "" if it worked

	ctx  context.Context // parent of every read; cancelled by Stop
	stop context.CancelFunc
}

// CodexUsageMsg carries the answer of a background Codex read.
type CodexUsageMsg struct {
	Limits codexcli.Limits
	Err    error
}

// codexReady reports whether Codex has been found logged in (the shared check
// in settingsview). Until then no codex process is started.
func codexReady(h Host) bool {
	c := h.CodexLogin()
	return c.Known && c.Why == ""
}

// installed reports whether codex is on PATH, looked up once.
func (u *CodexUsage) installed() bool {
	if !u.PathKnown {
		u.PathKnown, u.Installed = true, CodexOnPath()
	}
	return u.Installed
}

// Cmd starts the work the usage figure needs, when the one screen is showing. The first
// time, with Codex on PATH and its login not yet checked, it starts that check
// (the very one Settings runs). Once Codex is known to be logged in it
// starts a read when the last one is old enough. It returns nil otherwise, so
// Arbor never starts codex in the other views, or for an owner without Codex.
// A read runs as a Cmd, off the Update loop, and ends early when Arbor shuts
// down.
func (u *CodexUsage) Cmd(h Host) tea.Cmd {
	if h.CurrentView() != common.ViewAgents {
		return nil
	}
	// The startup check already runs when Codex is the chosen provider.
	if c := h.CodexLogin(); !c.Known && !u.CheckAsked && !c.Chosen && u.installed() {
		u.CheckAsked = true
		return h.AskCodexCheck()
	}
	if u.Busy || !codexReady(h) {
		return nil
	}
	wait := u.Wait
	if wait == 0 {
		wait = CodexUsageEvery
	}
	if !u.At.IsZero() && time.Since(u.At) < wait {
		return nil
	}
	if u.ctx == nil {
		u.ctx, u.stop = context.WithCancel(context.Background())
	}
	if u.ctx.Err() != nil { // shut down
		return nil
	}
	u.Busy = true
	parent := u.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, codexUsageTimeout)
		defer cancel()
		l, err := CodexLimits(ctx)
		return CodexUsageMsg{Limits: l, Err: err}
	}
}

// Stop cancels a running read and keeps new ones from starting. Shutdown calls
// it.
func (u *CodexUsage) Stop() {
	if u.ctx == nil {
		u.ctx, u.stop = context.WithCancel(context.Background())
	}
	u.stop()
}

// Ctx is the parent of every read (nil before the first one starts); it ends
// when Stop is called.
func (u *CodexUsage) Ctx() context.Context { return u.ctx }

// Handle records the answer of a Codex read. A failed read keeps the last good
// figures and only adds the reason.
func (u *CodexUsage) Handle(msg CodexUsageMsg) {
	u.Busy, u.At = false, time.Now()
	if msg.Err == nil {
		u.Limits, u.Why, u.Wait = &msg.Limits, "", CodexUsageEvery
		u.ReadAt = u.At
		return
	}
	u.Why = strings.TrimPrefix(ui.OneLine(msg.Err.Error()), "codex app-server ")
	u.Wait = CodexUsageBackoff
	if errors.Is(msg.Err, codexcli.ErrNotInstalled) {
		u.Wait = CodexUsageEvery
	}
}
