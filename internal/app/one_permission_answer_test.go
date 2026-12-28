package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAnIdentityWithAPermissionLineNeverSkipsOnAnyProgram(t *testing.T) {
	for _, k := range programs.All() {
		for _, c := range []struct {
			name, lines string
			skips       bool
		}{
			{"permission", "permission: auto\n", false},
			{"skip", "skip_permissions: true\n", true},
			{"both", "permission: auto\nskip_permissions: true\n", false},
			{"neither", "", false},
		} {
			t.Run(k.Name+"/"+c.name, func(t *testing.T) {
				e := newDeskEnv(t)
				e.writeRole(t, "one.md", "---\nname: One\nkind: agent\nbackend: any\n"+c.lines+"---\nYou help.\n")
				opts, problem := e.m.resolveAgentStartOn("One", k.ID)
				if problem != "" {
					t.Fatal(problem)
				}
				if want := c.skips && k.Launch().SkipFlag != ""; opts.SkipPermissions != want {
					t.Errorf("skips: %v, want %v (%+v)", opts.SkipPermissions, want, opts)
				}
				wantMode := ""
				if c.lines != "" && !c.skips && k.Has(programs.PermissionModes) {
					wantMode = "auto"
				}
				if opts.Permission != wantMode {
					t.Errorf("mode %q, want %q", opts.Permission, wantMode)
				}
			})
		}
	}
}
