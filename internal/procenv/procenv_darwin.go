package procenv

import "golang.org/x/sys/unix"

func read(pid int) (Process, error) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return Process{}, ErrCannotTell
	}
	return parseProcargs2(raw)
}
