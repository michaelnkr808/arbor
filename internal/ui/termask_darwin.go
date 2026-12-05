package ui

import "golang.org/x/sys/unix"

// The ioctl requests that read and set the terminal's mode (termask.go).
const (
	ioctlGetTermios = unix.TIOCGETA
	ioctlSetTermios = unix.TIOCSETA
)
