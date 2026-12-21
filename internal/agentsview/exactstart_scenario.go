//go:build arbor_scenario

package agentsview

import (
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

func init() {
	truePS := os.Getenv("ARBOR_SCENARIO_TRUE_PS")
	if truePS == "" {
		return
	}
	standInExact = func(pids []int) (map[int]claudecode.ExactStart, string) {
		system, _ := claudecode.ExactStarts(pids)
		out := map[int]claudecode.ExactStart{}
		for _, pid := range pids {
			printed, err := claudecode.PSStart(pid)
			if err != nil {
				continue
			}
			if e, ok := system[pid]; ok {
				out[pid] = claudecode.ExactStart{Printed: printed, At: e.At}
				continue
			}
			cmd := exec.Command(truePS, "-o", "lstart=", "-p", strconv.Itoa(pid))
			cmd.Env = []string{"TZ=UTC", "LC_ALL=C"}
			raw, err := cmd.Output()
			if err != nil {
				continue
			}
			if at := tracking.ParseStart(strings.TrimSpace(string(raw))); !at.IsZero() {
				out[pid] = claudecode.ExactStart{Printed: printed, At: at}
			}
		}
		return out, ""
	}
}
