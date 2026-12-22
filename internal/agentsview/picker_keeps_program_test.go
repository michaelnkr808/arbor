package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAnIdentityPickedAfterTheOwnerSetTheProgramLineKeepsThatProgram(t *testing.T) {
	programsOnPath(t, "grok", "muse", "opencode", "codex", "agy")
	other := []struct {
		role    workspace.Role
		program string
		id      string
	}{
		{workspace.Role{Name: "Cx", Kind: workspace.RoleAgent, Backend: workspace.BackendCodex}, "codex", programs.IDCodex},
		{workspace.Role{Name: "Gx", Kind: workspace.RoleAgent, Backend: workspace.BackendGrok}, "grok", programs.IDGrok},
	}
	for _, k := range programs.All() {
		if !k.Allows(programs.StartPicker) {
			continue
		}
		for _, id := range other {
			if id.id == k.ID {
				continue
			}
			t.Run(k.Name+" then "+id.role.Name, func(t *testing.T) {
				r := pinPickerRig(t)
				if k.ID == programs.IDClaudeCode {
					toProgram(t, r.s, "Codex")
				}
				toProgram(t, r.s, k.Name)
				chooseIdentityFromMenu(r, id.role, id.program)
				p := r.s.agents.Picker
				if got := pickerKind(p.runWord()).ID; got != k.ID {
					t.Errorf("the Program line is on %s, want %s", got, k.ID)
				}
				if got := p.Choices[lineIndex(t, r.s, "Program: ")].Label(); got != "Program: "+k.Name {
					t.Errorf("program line %q", got)
				}
			})
		}
	}
}

func TestAnIdentityPickedWithTheProgramLineUntouchedLandsOnItsOwnProgram(t *testing.T) {
	programsOnPath(t, "grok", "muse", "opencode", "codex", "agy")
	for _, id := range []struct {
		role    workspace.Role
		program string
		want    string
	}{
		{workspace.Role{Name: "Cx", Kind: workspace.RoleAgent, Backend: workspace.BackendCodex}, "codex", programs.IDCodex},
		{workspace.Role{Name: "Gx", Kind: workspace.RoleAgent, Backend: workspace.BackendGrok}, "grok", programs.IDGrok},
		{workspace.Role{Name: "Mx", Kind: workspace.RoleAgent, Backend: workspace.BackendMuse}, "muse", programs.IDMuse},
	} {
		t.Run(id.role.Name, func(t *testing.T) {
			r := pinPickerRig(t)
			chooseIdentityFromMenu(r, id.role, id.program)
			p := r.s.agents.Picker
			if got := pickerKind(p.runWord()).ID; got != id.want {
				t.Errorf("the Program line is on %s, want %s", got, id.want)
			}
		})
	}
}
