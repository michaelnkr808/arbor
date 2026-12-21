package arbormcp

import "golang.org/x/sys/unix"

func ParentOf(pid int) (int, error) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return 0, err
	}
	if int(k.Proc.P_pid) != pid {
		return 0, errNoProcess
	}
	return int(k.Eproc.Ppid), nil
}
