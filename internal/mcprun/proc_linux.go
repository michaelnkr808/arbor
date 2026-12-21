package mcprun

import (
	"os/exec"
	"runtime"
	"syscall"
)

func dieWithLauncher(cmd *exec.Cmd) func() {
	runtime.LockOSThread()
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	return runtime.UnlockOSThread
}
