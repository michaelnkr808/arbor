package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func anyRole() workspace.Role {
	return workspace.Role{Name: "Anyone", Kind: workspace.RoleAgent, Models: map[string]string{workspace.BackendCodex: "gpt-5.5"}}
}

func cycleTo(t *testing.T, s *State, id string) {
	t.Helper()
	at := lineIndex(t, s, "Program: ")
	for i := 0; i <= len(pickerPrograms); i++ {
		if pickerKind(s.agents.Picker.runWord()).Known() && pickerKind(s.agents.Picker.runWord()).ID == id {
			return
		}
		s.agents.Picker.Cursor = at
		press(s, "enter")
	}
	t.Fatalf("the Program line never reached %s", id)
}

func TestAnAnyProgramIdentityOpensWithNoProgramAndRefusesToStart(t *testing.T) {
	programsOnPath(t, "grok", "muse", "opencode", "codex", "agy")
	r := pinPickerRig(t)
	chooseIdentityFromMenu(r, anyRole(), "")
	p := r.s.agents.Picker
	if got := p.Choices[lineIndex(t, r.s, "Program: ")].Label(); got != "Program: " {
		t.Errorf("the Program line reads %q, want it blank", got)
	}
	why := r.s.programProblem(p)
	if !strings.Contains(why, "runs on any program") {
		t.Errorf("no refusal: %q", why)
	}
	p.Cursor = 0
	press(r.s, "enter")
	if r.s.agents.Prompt.agent != nil {
		t.Error("the name question opened with no program picked")
	}
	if !strings.Contains(r.h.notice, "runs on any program") {
		t.Errorf("notice %q", r.h.notice)
	}
	for _, line := range []string{"Model: ", "Effort: "} {
		if got := p.Choices[lineIndex(t, r.s, line)].Label(); !strings.Contains(got, "after the program") {
			t.Errorf("%s reads %q", line, got)
		}
	}
}

func TestAnAnyProgramIdentityStartsOnTheProgramPickedWithItsModelLinePreselected(t *testing.T) {
	programsOnPath(t, "grok", "muse", "opencode", "codex", "agy")
	for _, k := range programs.All() {
		if !k.Allows(programs.StartPicker) {
			continue
		}
		t.Run(k.Name, func(t *testing.T) {
			r := pinPickerRig(t)
			chooseIdentityFromMenu(r, anyRole(), "")
			cycleTo(t, r.s, k.ID)
			p := r.s.agents.Picker
			if why := r.s.programProblem(p); strings.Contains(why, "runs on any program") {
				t.Errorf("still refused after picking %s: %q", k.Name, why)
			}
			if got := p.Choices[lineIndex(t, r.s, "Program: ")].Label(); !strings.HasSuffix(got, k.Name) {
				t.Errorf("Program line %q", got)
			}
			if k.IsCodex() && p.Model != "gpt-5.5" {
				t.Errorf("the identity's model.codex line was not preselected: %q", p.Model)
			}
			if k.IsCodex() {
				p.Cursor = 0
				press(r.s, "enter")
				if c := r.s.agents.Prompt.agent; c == nil || c.onProgram != programs.IDCodex || c.Model != "gpt-5.5" {
					t.Errorf("the start is %+v (notice %q), want Codex with gpt-5.5", c, r.h.notice)
				}
			}
			if k.IsClaudeCode() && p.Model == "gpt-5.5" {
				t.Error("Codex's model went to Claude Code")
			}
		})
	}
}

func TestAnAnyProgramIdentityKeepsAProgramTheOwnerSet(t *testing.T) {
	programsOnPath(t, "grok", "muse", "opencode", "codex", "agy")
	r := pinPickerRig(t)
	toProgram(t, r.s, "Grok Build")
	chooseIdentityFromMenu(r, anyRole(), "")
	if got := pickerKind(r.s.agents.Picker.runWord()).ID; got != programs.IDGrok {
		t.Errorf("the Program line is on %q, want Grok Build", got)
	}
}
