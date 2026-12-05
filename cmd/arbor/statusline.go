package main

import (
	"os"
	"time"

	"github.com/michaelnkr808/arbor/internal/usagehook"
)

// exitIfStatusLine handles `arbor statusline ...` before the flags and before
// the tmux self-start: it is the status line command of the Claude agents
// Arbor starts, it saves the usage figures, and it always exits 0.
func exitIfStatusLine(args []string) {
	if len(args) > 0 && args[0] == "statusline" {
		os.Exit(usagehook.RunCommand(args[1:], os.Stdin, os.Stdout, time.Now()))
	}
}
