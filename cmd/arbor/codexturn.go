package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// exitIfCodexTurn handles `arbor codex-turn ...` before the flags and before
// the tmux self-start: Codex runs it after each turn of an agent Arbor
// started (its notify setting, tmuxdesk ReportCommand). It always exits 0,
// unless it becomes the person's own notify command (runCodexTurn).
func exitIfCodexTurn(args []string) {
	if len(args) > 0 && args[0] == tmuxdesk.ReportWord {
		os.Exit(runCodexTurn(args[1:], time.Now()))
	}
}

// runCodexTurn is `arbor codex-turn --config-dir HOME --agent NAME --key KEY
// PAYLOAD`: it keeps the conversation id in PAYLOAD (Codex's notify
// object) as the agent's report in HOME (workspace.SaveTurnReport), and
// nothing else of it. It prints nothing, reads no network, and returns 0
// whatever happens: a report that is not exactly that shape, for a start
// with no report file, with the wrong secret, or with an id not shaped like
// Codex's, is dropped.
//
// With the person's own notify command after a "--" (tmuxdesk WrapWord),
// `... --key KEY -- WORD... PAYLOAD`, it then becomes that command, whether
// or not the report could be kept: the process Codex started runs their
// program with their words and PAYLOAD last (runTheirs), as Codex would
// have run it.
func runCodexTurn(args []string, now time.Time) int {
	report, theirs := args, []string(nil)
	if len(args) >= 9 && args[6] == tmuxdesk.WrapWord {
		report = append(args[:6:6], args[len(args)-1])
		theirs = args[7:]
	}
	keepTurn(report, now)
	if theirs != nil {
		_ = runTheirs(theirs)
	}
	return 0
}

// keepTurn keeps the report of a turn, `--config-dir HOME --agent NAME --key
// KEY PAYLOAD`, as runCodexTurn says.
func keepTurn(args []string, now time.Time) {
	if len(args) != 7 || args[0] != "--config-dir" || args[2] != "--agent" || args[4] != "--key" {
		return
	}
	home, name, key, payload := args[1], args[3], args[5], args[6]
	if !filepath.IsAbs(home) {
		return
	}
	thread, ok := codexcli.TurnThread(payload)
	if !ok {
		return
	}
	_ = workspace.Open(home).SaveTurnReport(name, key, thread, now)
}

// runTheirs replaces this process with the program argv[0], found on PATH as
// Codex finds it (a PATH entry that is not absolute included), given argv
// and this process's environment, folder and open files, which are the ones
// Codex gave it. It returns only when that can't be done.
var runTheirs = func(argv []string) error {
	path, err := exec.LookPath(argv[0])
	if err != nil && !errors.Is(err, exec.ErrDot) {
		return err
	}
	return syscall.Exec(path, argv, os.Environ())
}
