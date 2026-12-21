//go:build arbor_scenario

package main

import (
	"os"
	"time"
)

// Only in the scenario suite's build of Arbor (go build -tags
// arbor_scenario): ARBOR_SCENARIO_OFFER_WAIT=<duration> sets how long the
// first-run offer waits for setup's scan, so a loaded test machine (the
// race detector, many desks at once) does not skip the offer a scenario
// wants to see. ARBOR_SCENARIO_NO_LOGIN_SHELL=1 stops the PATH repair from
// running any login shell. Unset, nothing changes.
func init() {
	loginShellOff = scenarioNoLoginShell(os.Getenv)
	if v := os.Getenv("ARBOR_SCENARIO_OFFER_WAIT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			offerScanWait = d
		}
	}
}

func scenarioNoLoginShell(getenv func(string) string) bool {
	return getenv("ARBOR_SCENARIO_NO_LOGIN_SHELL") != ""
}
