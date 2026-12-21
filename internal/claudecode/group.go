package claudecode

import (
	"os/exec"

	"github.com/michaelnkr808/arbor/internal/procgroup"
)

func ownGroup(cmd *exec.Cmd) {
	procgroup.Own(cmd)
	cmd.Cancel = func() error {
		procgroup.Kill(cmd)
		return nil
	}
}
