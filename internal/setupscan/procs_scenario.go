//go:build arbor_scenario

package setupscan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// Only in the scenario suite's build of Arbor (go build -tags
// arbor_scenario), so the claude sessions of whoever runs the suite never
// show up (or add their folders) in a desk's checklist. Unset, nothing
// changes.
//
//   - ARBOR_SCENARIO_SETUP_NO_PROCS set: the real scan sees no running
//     programs at all.
//   - ARBOR_SCENARIO_SETUP_CLAUDE_DIR=<folder>: the real scan sees every
//     program, but of the claude ones only those started by a full path in
//     that folder (the suite's stand-in, started by hand on purpose).
func init() {
	if os.Getenv("ARBOR_SCENARIO_SETUP_NO_PROCS") != "" {
		realProcs = func(context.Context) ([]Proc, error) { return nil, nil }
		return
	}
	if dir := os.Getenv("ARBOR_SCENARIO_SETUP_CLAUDE_DIR"); dir != "" {
		realProcs = func(ctx context.Context) ([]Proc, error) {
			procs, err := readProcs(ctx)
			if err != nil {
				return nil, err
			}
			var keep []Proc
			for _, p := range procs {
				f := strings.Fields(p.Command)
				if claudeCommand(p.Command) && (len(f) == 0 || filepath.Dir(f[0]) != filepath.Clean(dir)) {
					continue
				}
				keep = append(keep, p)
			}
			return keep, nil
		}
	}
}
