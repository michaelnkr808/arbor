package selfupdate

import (
	"runtime"

	"golang.org/x/sys/unix"
)

const system = "macos"

func processor() string {
	if v, err := unix.SysctlUint32("sysctl.proc_translated"); err == nil && v == 1 {
		return "arm64"
	}
	return runtime.GOARCH
}
