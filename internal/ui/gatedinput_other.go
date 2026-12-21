//go:build !darwin && !linux

package ui

import "os"

// isTerminal is false here: Arbor runs on macOS and Linux only, and elsewhere
// Program leaves the keyboard to Bubble Tea as it is.
func isTerminal(*os.File) bool { return false }
