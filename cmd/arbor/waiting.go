package main

import (
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// `arbor waiting`: one short line for a tmux status line.
//
// The idea in plain words: the running Arbor leaves a note in its home with
// how many agents need you (internal/app/waiting.go). This reads that note and
// prints "2 need you", "2 need you · 1 asked" (asked is the guess that an agent
// asked a question, which W also visits), "1 asked", or nothing. It asks nothing of tmux, the network or any
// model, so it is safe to run every few seconds. Plain text only: tmux reads
// "#" in a status line as a format, and a terminal reads escape codes.
//
//	arbor waiting           prints nothing when nobody waits or Arbor is not running
//	arbor waiting --always  prints "0 need you" or "arbor off" instead of nothing

// waitingLine is the text for the note: "" for nothing to show. ok is false
// when there is no fresh note (Arbor is not running).
func waitingLine(w workspace.Waiting, ok, always bool) string {
	switch {
	case !ok:
		if always {
			return "arbor off"
		}
		return ""
	case w.Need == 0 && w.Asked == 0:
		if always {
			return "0 need you"
		}
		return ""
	case w.Need == 0:
		return strconv.Itoa(w.Asked) + " asked"
	}
	line := strconv.Itoa(w.Need) + " need you"
	if w.Need == 1 {
		line = "1 needs you"
	}
	if w.Asked > 0 {
		line += " · " + strconv.Itoa(w.Asked) + " asked"
	}
	return line
}

// runWaiting is `arbor waiting`. The exit status is 0 whatever it prints.
func runWaiting(args []string, configDir string, now time.Time, stdout, stderr io.Writer) int {
	always := false
	for _, a := range args {
		if a != "--always" {
			fmt.Fprintln(stderr, "arbor waiting: the only option is --always")
			return 2
		}
		always = true
	}
	home, err := arborHome(configDir)
	if err != nil {
		if always {
			fmt.Fprintln(stdout, "arbor off")
		}
		return 0
	}
	w, ok := workspace.ReadWaiting(home, now)
	if line := waitingLine(w, ok, always); line != "" {
		fmt.Fprintln(stdout, line)
	}
	return 0
}
