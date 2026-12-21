package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/hooks"
)

// Arbor quitting stops the hooks: Shutdown, which every way out runs, stops
// the runner, so no hook starts after it and one still running is killed.
func TestShutdownStopsTheHooks(t *testing.T) {
	d := newDeskEnv(t)
	r := hooks.New(t.TempDir(), nil)
	d.m.EnableHooks(r)
	d.m.Shutdown()
	if res := r.Run(hooks.Job{Event: "needs_you", Argv: []string{"/usr/bin/true"}, Key: "k"}); !res.Dropped {
		t.Errorf("a hook ran after Shutdown: %+v", res)
	}
}
