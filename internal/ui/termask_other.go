//go:build !darwin && !linux

package ui

import (
	"os"
	"time"
)

// AskTerminal never asks on this system.
func AskTerminal(in, out *os.File, term string, timeout time.Duration) TermAnswer {
	return TermAnswer{}
}
