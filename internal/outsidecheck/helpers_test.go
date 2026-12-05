package outsidecheck

import (
	"time"

	"github.com/michaelnkr808/arbor/internal/autopilot"
)

// runState is an autopilot run that began on the evening of 26 Nov in cwd.
func runState(cwd string) autopilot.State {
	return autopilot.State{Run: "r1", Phase: autopilot.PhaseOn, Started: time.Date(2026, 11, 26, 18, 0, 0, 0, time.UTC),
		Target: autopilot.Target{Cwd: cwd}}
}
