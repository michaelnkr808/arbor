package agentsview

import (
	"fmt"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func chooseIdentityFromMenu(r *startRig, role workspace.Role, program string) {
	p := r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(role))
	r.h.resolved = tmuxdesk.StartOptions{Program: program}
	p.Menu = &pickerMenu{kind: choiceIdentity}
	r.s.menuPick(p, menuItem{identity: len(p.Identities) - 1})
	p.Menu = nil
	r.s.syncPicker(p)
}

func startedKind(o tmuxdesk.StartOptions) string {
	if o.Program == "" {
		return programs.IDClaudeCode
	}
	return programs.ByProgram(o.Program).ID
}

func TestAnIdentityLandsOnItsOwnProgramAndStartsFromEveryProgramLinePosition(t *testing.T) {
	identities := []struct {
		role    workspace.Role
		program string
		want    string
	}{
		{workspace.Role{Name: "Gx", Kind: workspace.RoleAgent, Backend: workspace.BackendGrok}, "grok", programs.IDGrok},
		{workspace.Role{Name: "Cx", Kind: workspace.RoleAgent, Backend: workspace.BackendCodex}, "codex", programs.IDCodex},
		{workspace.Role{Name: "Lx", Kind: workspace.RoleAgent, Backend: workspace.BackendClaudeCode}, "", programs.IDClaudeCode},
	}
	for _, claude := range []bool{true, false} {
		positions := []string{"Claude Code", "Codex", "Grok Build"}
		if !claude {
			positions = []string{"OpenCode", "Grok Build"}
		}
		for _, pos := range positions {
			for _, id := range identities {
				if !claude && id.want == programs.IDClaudeCode {
					continue
				}
				var r *startRig
				if claude {
					r = grokPickerRig(t, true)
				} else {
					r = noClaudeRigWithAll(t)
					r.s.openPickerFor(startTarget{})
					press(r.s, "j", "enter")
				}
				toProgram(t, r.s, pos)
				chooseIdentityFromMenu(r, id.role, id.program)
				p := r.s.agents.Picker
				want := id.want
				if p.programSet {
					want = programIDNamed(pos)
				}
				if got := pickerKind(p.runWord()).ID; got != want {
					t.Errorf("claude %v, %s, %s: the Program line is on %s, want %s", claude, pos, id.role.Name, got, want)
					continue
				}
				if why := r.s.programProblem(p); why != "" {
					t.Errorf("claude %v, %s, %s: %q", claude, pos, id.role.Name, why)
					continue
				}
				if !claude {
					continue
				}
				t.Run(fmt.Sprintf("from %s with %s", pos, id.role.Name), func(t *testing.T) {
					if o := r.startNamed(t, "ag"); startedKind(o) != want {
						t.Errorf("started %+v", o)
					}
				})
			}
		}
	}
}
