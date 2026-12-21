//go:build darwin || linux

package ui

import (
	"os"

	"golang.org/x/sys/unix"
)

// isTerminal reports whether f is a terminal (Program gates only then).
func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), ioctlGetTermios)
	return err == nil
}
