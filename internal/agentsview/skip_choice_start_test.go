package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAStartRecordsSkipAsChosenOnlyWhenTabPickedIt(t *testing.T) {
	for _, k := range programs.All() {
		for _, c := range []struct {
			name                 string
			role                 workspace.Role
			general, tab         bool
			skips, chosenForThis bool
		}{
			{"Tab", workspace.Role{Name: "One"}, false, true, true, true},
			{"Tab over a mode", workspace.Role{Name: "One", Permission: "auto"}, false, true, true, true},
			{"the general setting", workspace.Role{Name: "One"}, true, false, true, false},
			{"the identity's own skip", workspace.Role{Name: "One", SkipPermissions: true}, false, false, true, false},
			{"nothing", workspace.Role{Name: "One"}, false, false, false, false},
		} {
			t.Run(k.Name+"/"+c.name, func(t *testing.T) {
				r := ownModeRig(t)
				r.h.defaultSkip = c.general
				hasSkip := k.Launch().SkipFlag != ""
				r.h.resolved.SkipPermissions = hasSkip && c.role.SkipPermissions
				c.role.Kind, c.role.Backend = workspace.RoleAgent, k.ID
				p := r.s.agents.Picker
				p.Identities = append(p.Identities, roleChoice(c.role))
				p.chooseIdentity(len(p.Identities) - 1)
				r.s.syncPicker(p)
				if c.tab {
					press(r.s, "tab")
				}
				o := r.startNamed(t, "keen")
				if o.SkipPermissions != (hasSkip && c.skips) {
					t.Fatalf("started with skip %v", o.SkipPermissions)
				}
				if got := r.s.agents.Started["keen"]; got.SkipChosen != (hasSkip && c.chosenForThis) {
					t.Errorf("chosen %v: %+v", got.SkipChosen, got)
				}
			})
		}
	}
}
