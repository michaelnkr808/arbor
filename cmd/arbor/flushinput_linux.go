package main

import (
	"os"

	"golang.org/x/sys/unix"
)

func flushInput(terminal *os.File) error {
	return unix.IoctlSetInt(int(terminal.Fd()), unix.TCFLSH, unix.TCIFLUSH)
}
