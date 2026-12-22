//go:build arbor_scenario

package app

import "os"

func init() {
	if os.Getenv("ARBOR_SCENARIO_USAGE_AUTO") == "" {
		usageClaudeOnPath = func() bool { return false }
	}
}
