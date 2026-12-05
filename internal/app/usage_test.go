package app

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/codexusage"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
)

// These tests cover the Usage section of Home. Codex's answer comes from a
// replaced codexusage.CodexLimits, so no codex program starts.

// codexReadyEnv is a Home environment whose Codex check has said "ready".
func codexReadyEnv(t *testing.T) *homeEnv {
	t.Helper()
	e := newHomeEnv(t, true, keys.DefaultSettings())
	e.m.keys.CodexKnown, e.m.keys.CodexWhy = true, ""
	return e
}

// stubCodexLimits replaces the Codex read for one test and counts the calls.
func stubCodexLimits(t *testing.T, l codexcli.Limits, err error) *int {
	t.Helper()
	old := codexusage.CodexLimits
	calls := 0
	codexusage.CodexLimits = func(context.Context) (codexcli.Limits, error) { calls++; return l, err }
	t.Cleanup(func() { codexusage.CodexLimits = old })
	return &calls
}

// readCodex runs the Codex read the way the program would: the Cmd Update
// would return, then its answer fed back in.
func readCodex(t *testing.T, m *Model) {
	t.Helper()
	cmd := m.codexUsageCmd()
	if cmd == nil {
		t.Fatal("no Codex read was started")
	}
	m.handleCodexUsage(cmd().(codexUsageMsg))
}

var bothWindows = codexcli.Limits{
	Primary:   &codexcli.Window{UsedPercent: 1, Minutes: 300},
	Secondary: &codexcli.Window{UsedPercent: 2, Minutes: 10080},
}

// codexOnPathFor makes codex look installed (or not) for one test and counts
// the login checks.
func codexOnPathFor(t *testing.T, installed bool, loginWhy string) *int {
	t.Helper()
	oldPath, oldStatus := codexusage.CodexOnPath, common.CodexStatus
	checks := 0
	codexusage.CodexOnPath = func() bool { return installed }
	common.CodexStatus = func() string { checks++; return loginWhy }
	t.Cleanup(func() { codexusage.CodexOnPath, common.CodexStatus = oldPath, oldStatus })
	return &checks
}

func TestHomeDoesNotDoubleCheckWhenCodexIsTheProvider(t *testing.T) {
	checks := codexOnPathFor(t, true, "")
	settings := keys.DefaultSettings()
	settings.Provider = keys.Codex
	e := newHomeEnv(t, true, settings)
	e.m.keys.Settings.Provider = keys.Codex
	e.m.view = common.ViewAgents
	if e.m.codexUsageCmd() != nil {
		t.Error("Home started a check although the startup one covers Codex")
	}
	if *checks != 0 {
		t.Errorf("checks = %d", *checks)
	}
}

func TestCodexReadHappensOnlyOnHomeAndNotTooOften(t *testing.T) {
	calls := stubCodexLimits(t, bothWindows, nil)
	e := codexReadyEnv(t)

	e.m.view = common.ViewSettings
	if e.m.codexUsageCmd() != nil {
		t.Error("a read was started outside Home")
	}
	e.m.view = common.ViewAgents
	cmd := e.m.codexUsageCmd()
	if cmd == nil {
		t.Fatal("no read on Home")
	}
	if e.m.codexUsageCmd() != nil {
		t.Error("a second read started while the first was running")
	}
	e.m.handleCodexUsage(cmd().(codexUsageMsg))
	if *calls != 1 {
		t.Errorf("calls = %d, want 1", *calls)
	}
	if e.m.codexUsageCmd() != nil {
		t.Error("a read started right after the last one")
	}
	e.m.codexUse.At = time.Now().Add(-codexUsageEvery - time.Second)
	if e.m.codexUsageCmd() == nil {
		t.Error("no read once the last one is old")
	}
}

func TestNotInstalledRetriesOnTheNormalTick(t *testing.T) {
	e := codexReadyEnv(t)
	e.m.view = common.ViewAgents
	stubCodexLimits(t, codexcli.Limits{}, codexcli.ErrNotInstalled)
	readCodex(t, e.m)
	e.m.codexUse.At = time.Now().Add(-codexUsageEvery - time.Second)
	if e.m.codexUsageCmd() == nil {
		t.Error("no retry after the normal interval when codex was not installed")
	}
}

func TestShutdownCancelsARunningCodexRead(t *testing.T) {
	e := codexReadyEnv(t)
	e.m.view = common.ViewAgents
	old := codexusage.CodexLimits
	started := make(chan struct{})
	codexusage.CodexLimits = func(ctx context.Context) (codexcli.Limits, error) {
		close(started)
		<-ctx.Done()
		return codexcli.Limits{}, ctx.Err()
	}
	t.Cleanup(func() { codexusage.CodexLimits = old })

	cmd := e.m.codexUsageCmd()
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	<-started
	e.m.stopCodexUsage()
	select {
	case msg := <-done:
		if err := msg.(codexUsageMsg).Err; !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the read kept running after stopCodexUsage")
	}
	e.m.codexUse.Busy, e.m.codexUse.At = false, time.Time{}
	if e.m.codexUsageCmd() != nil {
		t.Error("a new read started after shutdown")
	}
}

func TestShutdownCallsStopCodexUsage(t *testing.T) {
	e := codexReadyEnv(t)
	e.m.Shutdown()
	if e.m.codexUse.Ctx() == nil || e.m.codexUse.Ctx().Err() == nil {
		t.Error("Shutdown did not cancel the Codex read context")
	}
}

// A good read keeps the time it was read; a later failed read does not move it.
func TestCodexUsageKeepsTheReadTime(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.handleCodexUsage(codexUsageMsg{Limits: codexcli.Limits{}})
	read := m.codexUse.ReadAt
	if read.IsZero() {
		t.Fatal("a good read left no read time")
	}
	m.handleCodexUsage(codexUsageMsg{Err: errors.New("boom")})
	if !m.codexUse.ReadAt.Equal(read) {
		t.Error("a failed read moved the read time")
	}
}
