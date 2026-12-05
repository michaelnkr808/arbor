//go:build arbor_scenario

package agentsview

import (
	"errors"
	"os"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

// Only in the scenario suite's build of Arbor (go build -tags
// arbor_scenario, internal/scenario Build): while the file
// ARBOR_SCENARIO_PS_FAIL names exists, every ps read of the Agents view
// fails, as when ps gives no clean answer, so a scenario can make Arbor
// write a record whose identity it could not read (agent-tracking.md, "Records are whole
// when written") and then let a later poll read it. Unset, nothing changes.
func init() {
	flag := os.Getenv("ARBOR_SCENARIO_PS_FAIL")
	if flag == "" {
		return
	}
	SetStandInPS(func(pid int) (string, error) {
		if _, err := os.Stat(flag); err == nil {
			return "", errors.New("ps gives no answer (scenario)")
		}
		return claudecode.PSStart(pid)
	})
}
