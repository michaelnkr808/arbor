package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// `arbor desk`: what another computer runs to show this computer's own
// Arbor (Enter on a machine's heading, agentsview/agents_viewer.go runs
// "ssh -t this-mac arbor desk").
//
// The idea in plain words: plain "arbor" started in the home folder would
// refuse when the desk here was opened for a project folder ("Arbor is open
// for ..."), which is no use from another computer: there you want this
// computer's desk, whatever it was opened for. So when the tmux session
// "arbor" carries Arbor's mark, this becomes "tmux -u attach-session -t
// =arbor". When there is no such session, it is plain "arbor" started in the
// home folder. A session called "arbor" without the mark is someone else's:
// it is not attached, and the line printed says so.

// deskOps is what runDesk needs; tests replace the parts.
type deskOps struct {
	// Repair makes sure tmux is on PATH (repairPath).
	Repair func(need []string) error
	// Tmux runs one tmux command and returns its output.
	Tmux func(args ...string) (string, error)
	// LookPath finds tmux for Exec.
	LookPath func(string) (string, error)
	// Exec replaces this process (syscall.Exec); it returns only on failure.
	Exec func(path string, argv, env []string) error
}

func realDeskOps() deskOps {
	return deskOps{
		Repair: repairPath,
		Tmux: func(args ...string) (string, error) {
			out, err := exec.Command("tmux", args...).Output()
			return string(out), err
		},
		LookPath: exec.LookPath,
		Exec:     syscall.Exec,
	}
}

// runDesk is `arbor desk`. fallback is true when there is no desk to attach
// to: the caller then starts as plain arbor in the home folder. Otherwise the
// exit status is code (it returns only when it did not become tmux).
func runDesk(args []string, stderr io.Writer, ops deskOps) (code int, fallback bool) {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "arbor desk: takes no arguments")
		return 2, false
	}
	if err := ops.Repair([]string{"tmux"}); err != nil {
		return 0, true // no tmux: plain arbor says what it can do without it
	}
	if _, err := ops.Tmux("has-session", "-t", "="+tmuxSession); err != nil {
		return 0, true // no session called arbor (or no tmux server at all)
	}
	mark, err := ops.Tmux("show-options", "-t", optionTarget(tmuxSession), "-qv", deskOption)
	if err != nil || strings.TrimSpace(mark) != "1" {
		fmt.Fprintln(stderr, "arbor desk: the tmux session called "+tmuxSession+" here is not Arbor's desk, so it is not opened")
		return 1, false
	}
	bin, err := ops.LookPath("tmux")
	if err != nil {
		fmt.Fprintln(stderr, "arbor desk:", err)
		return 1, false
	}
	// -u: the other computer's viewer is always a UTF-8 terminal pane, and
	// ssh may have sent no locale.
	err = ops.Exec(bin, []string{"tmux", "-u", "attach-session", "-t", "=" + tmuxSession}, os.Environ())
	fmt.Fprintln(stderr, "arbor desk: could not start tmux:", err)
	return 1, false
}

// withoutDesk is Arbor's arguments with the word "desk" taken out: the flags
// before it stay, so a plain arbor started for the desk gets them.
// positional is how many arguments the flags left (flag.NArg).
func withoutDesk(args []string, positional int) []string {
	at := len(args) - positional
	if at < 0 || at >= len(args) || args[at] != "desk" {
		return args
	}
	return append(append([]string{}, args[:at]...), args[at+1:]...)
}
