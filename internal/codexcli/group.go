package codexcli

import (
	"os/exec"

	"github.com/michaelnkr808/arbor/internal/procgroup"
)

// ownGroup makes the program lead a process group of its own and makes
// cancelling the call's context end the whole group, so a cancel or a time
// limit leaves none of what codex started running.
func ownGroup(cmd *exec.Cmd) {
	procgroup.Own(cmd)
	cmd.Cancel = func() error {
		procgroup.Kill(cmd)
		return nil
	}
}
