package app

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/michaelnkr808/arbor/internal/agentops"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/codexusage"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/outsidecheck"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// The fake claude and fake tmux scripts are written ONCE per test run, here,
// and every test shares them (each test keeps its own answer files, found
// through FAKE_CLAUDE_DIR and the FAKE_TMUX_* variables, so sharing the script
// itself changes nothing).
//
// Why not one copy per test: macOS checks a program the first time it runs a
// file it has not seen before, and under heavy load that check can take a
// very long time. A test that started a freshly written script then sat in
// "waiting for the child to exit" for minutes (this is what made
// TestEnterOnARowThatVanishedDoesNothing look hung). A file that has already
// been run once is not checked again, so we write it once and run it once
// here, before any test starts.
var sharedFakeClaude, sharedFakeTmux string

// TestMain makes every test start as if the claude program were on PATH (so
// the status bar does not remind of it), so results do not depend on the
// machine running them. Tests that care set claudeAvailable themselves (see
// setClaudeAvailable).
// realCodexStatus is the real Codex check, kept for tests that run a fake codex
// program from PATH.
var realCodexStatus func() string

// listedStart is the start time psStandIn gives every listed process.
const listedStart = "Mon Nov 30 09:00:00 2026"

// psStandIn is ps for the tests' made-up processes: a pid runs, started at
// listedStart, while the running test's fake listing (FAKE_CLAUDE_DIR's
// agents.json) lists it, and has ended once it drops out of it. The test
// process itself runs (the poll asks ps about it to check the answer).
var selfStart = sync.OnceValues(func() (string, error) { return claudecode.PSStart(os.Getpid()) })

func noBackgroundCommands(int) ([]string, error) { return nil, nil }

var putRealBackground func()

func useRealBackground(t *testing.T) {
	t.Helper()
	putRealBackground()
	t.Cleanup(func() { agentsview.SetBackgroundCommands(noBackgroundCommands) })
}

func psStandIn(pid int) (string, error) {
	if pid == os.Getpid() {
		return selfStart()
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_CLAUDE_DIR"), "agents.json"))
	if err != nil {
		return "", err
	}
	var listed []struct {
		PID int `json:"pid"`
	}
	_ = json.Unmarshal(data, &listed)
	for _, l := range listed {
		if l.PID == pid {
			return listedStart, nil
		}
	}
	return "", errors.New("no such process")
}

func TestMain(m *testing.M) {
	// :close's look for a /close command (close.go) finds one: the tests'
	// homes have no close skill, and the tests of :close are about what it
	// does once it may type. close_command_test.go puts the real look back.
	closeCommandFound = func(string, string) bool { return true }
	// The look before a resume (host_tree.go ConversationCheck) reads the
	// real process table, where the tests' agents never run: none has the
	// conversation, unless a test says so. agentops' watch of a resumed
	// process is off too (the tests' processes are stand-ins).
	conversationHolder = func(string, string, string, string) (string, bool) { return "", false }
	agentops.ResumeSettle, agentops.EndedLookGap = 0, 0
	agentops.ProcessGone = func(int) bool { return true }
	closeWatch = func(func(context.Context, int) (string, string), int, string, string) error { return nil }
	agentops.WatchFreshStart = func(context.Context, func(context.Context, int) (string, string), int, string) error {
		return nil
	} // the same for :close's start (the scenario suite watches a real one)
	agentops.EndedRowStep, agentops.EndedRowWait = time.Millisecond, 3*time.Millisecond
	// No test reads a real claude's help: the claude the tests start takes
	// --session-id (the scenario suite reads its stand-in's help).
	agentsview.SessionIDKnown = func(context.Context, *tmuxdesk.Desk) bool { return true }
	homeAuto = false // the Home every launch opens would take the keys in every test; Home's tests turn it on
	// The inbox never reads in the background in a test unless the test asks
	// (inboxLive), never finds gh (so never reaches GitHub), and never opens a
	// browser; the inbox's tests give a model their own fakes.
	inboxAuto = false
	leadKeepAuto = false // the stale-brief nudge reads and types only where a test asks (leadkeep.go)
	outsideAuto = false  // the decisions-log read runs only where a test asks (outsidecheck.go)
	// No test reaches a real Codex: the outside check finds none unless a test
	// gives it a fake.
	outsideCodexClient = func() outsidecheck.Codex { return noCodex{} }
	inboxDefaultPoller = inboxview.Poller{LookPath: func(string) (string, error) { return "", exec.ErrNotFound }}
	openInBrowser = func(context.Context, string) error { return errors.New("no browser in tests") }
	common.ClaudeAvailable = func() bool { return true }
	realCodexStatus = common.CodexStatus
	common.CodexStatus = func() string { return "codex not found on PATH" }
	codexusage.CodexOnPath = func() bool { return false }
	usageAuto = false
	// No test reaches a real model for the team file's lines; a test that
	// wants answers sets its own fake.
	teamSummaryProvider = func(*Model) (llm.Provider, error) { return nil, errors.New("no model in tests") }
	// Nor a real :usage turn (a real claude -p on the owner's login, which
	// also outlived its test and wrote into its temp home); a test that wants
	// figures sets its own.
	runUsageProbe = func(context.Context) ([]llm.UsageWindow, error) {
		return nil, errors.New("no usage turn in tests")
	}
	codexusage.CodexLimits = func(context.Context) (codexcli.Limits, error) { return codexcli.Limits{}, codexcli.ErrNotInstalled }
	// A project whose Arbor home path is long puts its socket in the temp
	// folder (see bridge.SocketPath). Point the temp folder at a throwaway one
	// so the tests leave no socket files behind in the real one.
	tmp, err := os.MkdirTemp("", "arbtest")
	if err != nil {
		panic(err)
	}
	os.Setenv("TMPDIR", tmp)
	// Nothing a test runs reads the owner's own Claude files (the MCP tab
	// reads .claude.json in CLAUDE_CONFIG_DIR, else in HOME): HOME is an
	// empty folder of the run, and CLAUDE_CONFIG_DIR is unset, as the tests
	// of :close's look expect (a test that wants it sets its own).
	// TestTheClaudeReaderStaysInTheTempFolder checks it.
	testClaudeRoot = tmp
	os.Unsetenv("CLAUDE_CONFIG_DIR")
	home := filepath.Join(tmp, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	// No test's made-up process is one the real ps can see: a pid runs while
	// the test's fake listing lists it, with a fixed start (psStandIn).
	agentsview.SetStandInPS(psStandIn)
	putRealBackground = agentsview.SetBackgroundCommands(noBackgroundCommands)
	sharedFakeClaude = testkit.InstallFake(tmp, "claude", testkit.FakeClaudeScript())
	sharedFakeTmux = testkit.InstallFake(tmp, "tmux", testkit.FakeTmuxScript())
	unhide := hideRealPrograms()
	code := m.Run()
	unhide()
	os.RemoveAll(tmp)
	os.Exit(code)
}
