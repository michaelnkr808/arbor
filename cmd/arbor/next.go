package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// `arbor next`: take the owner to the next agent that needs them, from any
// tmux window.
//
// The idea in plain words: it leaves a note for the running Arbor ("do what W
// does", a file in Arbor's home, internal/workspace/waiting.go) and moves the
// tmux client that called it to Arbor's own window. It never types a key into
// any pane (a reply box may be open there), so Arbor decides what to do with
// the request: when a box is open it only says that someone is waiting. A file
// was chosen over a signal: no process id to keep, nothing to catch in the
// terminal program, and an old request can be told apart by its time.
//
// The only tmux commands it runs: look for Arbor's own session (by name and
// by the mark Arbor sets on it), look at the pane Arbor runs in, switch the
// caller's own client, and display-message for its one-line answers.

// nextOps is what runNext needs; tests replace the parts.
type nextOps struct {
	Home    string                                 // Arbor's home folder
	Now     func() time.Time                       // the clock
	Tmux    func(args ...string) (string, error)   // runs one tmux command
	InTmux  bool                                   // called from a tmux pane or key binding
	Request func(home string, now time.Time) error // leaves the jump request
}

func realNextOps(home string) nextOps {
	return nextOps{
		Home:    home,
		Now:     time.Now,
		InTmux:  os.Getenv("TMUX") != "",
		Request: workspace.RequestNext,
		Tmux: func(args ...string) (string, error) {
			out, err := exec.Command("tmux", args...).Output()
			return string(out), err
		},
	}
}

// runNext is `arbor next`. It returns the exit status.
func runNext(args []string, stderr io.Writer, ops nextOps) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "arbor next: takes no arguments")
		return 2
	}
	say := func(text string) { // one line, in tmux's own line when called from tmux
		if ops.InTmux {
			if _, err := ops.Tmux("display-message", text); err == nil {
				return
			}
		}
		fmt.Fprintln(stderr, text)
	}
	w, ok := workspace.ReadWaiting(ops.Home, ops.Now())
	if !ok {
		say("Arbor is not running")
		return 1
	}
	if w.Need+w.Asked == 0 {
		say("Nobody is waiting for you")
		return 0
	}
	if err := ops.Request(ops.Home, ops.Now()); err != nil {
		say("Could not ask Arbor: " + err.Error())
		return 1
	}
	if !ops.InTmux {
		fmt.Fprintln(stderr, "asked Arbor to jump to the next agent that needs you")
		return 0
	}
	target, ok := arborWindow(ops, w.Pane)
	if !ok {
		say("Asked Arbor, but its tmux session was not found")
		return 1
	}
	if _, err := ops.Tmux("switch-client", "-t", target); err != nil {
		say("Could not switch to Arbor: " + err.Error())
		return 1
	}
	return 0
}

// arborWindow finds the tmux target of Arbor's own window: its session (named
// arbor or arbor-desk and carrying Arbor's mark, as in desk.go) and, when the
// pane Arbor runs in is known and is in that session, that pane's window.
func arborWindow(ops nextOps, pane string) (string, bool) {
	for _, name := range []string{tmuxSession, tmuxSessionAlt} {
		if _, err := ops.Tmux("has-session", "-t", "="+name); err != nil {
			continue
		}
		mark, err := ops.Tmux("show-options", "-t", optionTarget(name), "-qv", deskOption)
		if err != nil || strings.TrimSpace(mark) != "1" {
			continue // a session with the name that is not Arbor's
		}
		if validPaneID(pane) {
			out, err := ops.Tmux("-u", "display-message", "-p", "-t", pane, "#{pane_id}\t#{session_name}\t#{window_id}")
			f := strings.Split(strings.TrimRight(out, "\n"), "\t")
			if err == nil && len(f) == 3 && f[0] == pane && f[1] == name && validWindowID(f[2]) {
				return "=" + name + ":" + f[2], true
			}
		}
		return optionTarget(name), true
	}
	return "", false
}

// validPaneID and validWindowID accept only tmux's own ids (%12, @3), so
// nothing from a file reaches tmux as anything else.
func validPaneID(s string) bool   { return validTmuxID(s, '%') }
func validWindowID(s string) bool { return validTmuxID(s, '@') }

func validTmuxID(s string, prefix byte) bool {
	if len(s) < 2 || s[0] != prefix {
		return false
	}
	for _, c := range s[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
