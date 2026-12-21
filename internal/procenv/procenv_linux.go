package procenv

import (
	"os"
	"strconv"
)

func read(pid int) (Process, error) {
	dir := "/proc/" + strconv.Itoa(pid) + "/"
	cmdline, err := os.ReadFile(dir + "cmdline")
	if err != nil {
		return Process{}, ErrCannotTell
	}
	environ, err := os.ReadFile(dir + "environ")
	if err != nil {
		return Process{}, ErrCannotTell
	}
	return parseProc(cmdline, environ)
}
