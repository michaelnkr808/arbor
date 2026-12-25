//go:build !linux

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

const fread = 1

func flushInput(terminal *os.File) error {
	return unix.IoctlSetPointerInt(int(terminal.Fd()), unix.TIOCFLUSH, fread)
}
