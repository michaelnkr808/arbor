package agentsview

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestANewAnyProgramIdentityComesBackWithTheProgramBlank(t *testing.T) {
	for _, last := range []string{programs.IDGrok, programs.IDCodex} {
		programsOnPath(t, "grok", "muse", "opencode", "codex", "agy")
		r := pinPickerRig(t)
		openPicker(t, r)
		ws := r.h.Workspace()
		if err := ws.CreateRole("fresh.md", "Fresh", workspace.RoleAgent); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ws.RolePath("fresh.md"), []byte("---\nname: Fresh\nkind: agent\nbackend: any\n---\nHelp.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := ws.SavePickerMemory(workspace.PickerMemory{Program: last}); err != nil {
			t.Fatal(err)
		}
		r.s.agents.NewAgent = &newAgent{file: "fresh.md", name: "Fresh", target: r.s.agents.Picker.Target, prev: r.s.agents.Picker}
		r.s.handleNewAgentEdited(NewAgentEditedMsg{})
		p := r.s.agents.Picker
		if got := p.Choices[lineIndex(t, r.s, "Program: ")].Label(); got != "Program: " {
			t.Errorf("last on %s: the Program line reads %q, want it blank (notice %q)", last, got, r.h.notice)
		}
		if strings.Contains(r.h.notice, "ready. Enter starts it") {
			t.Errorf("notice %q", r.h.notice)
		}
	}
}

func TestTheInboxOffersTheModelsTheStartPickerOffersForAnIdentity(t *testing.T) {
	for _, k := range programs.All() {
		if !k.Allows(programs.StartIdentity) || k.IsOpenCode() {
			continue
		}
		t.Run(k.Name, func(t *testing.T) {
			programsOnPath(t, "grok", "muse", "opencode", "codex", "agy")
			codexModelsHook(t, func() (modellist.Result, error) {
				return modellist.Result{Names: []string{"listed-one"}}, nil
			})
			r := pinPickerRig(t)
			chooseIdentityFromMenu(r, workspace.Role{Name: "Anyone", Kind: workspace.RoleAgent}, "")
			cycleTo(t, r.s, k.ID)
			p := r.s.agents.Picker
			lines, why, read := r.s.IdentityModels(k)
			if read != nil {
				lines = read()
				r.s.handleListedModels(listedModelsMsg{picker: p, program: p.modelsFor, gen: p.models.gen, res: modellist.Result{Names: []string{"listed-one"}}})
			}
			r.s.openMenu(p, choiceModel)
			if why != "" {
				if it := p.Menu.items[0]; it.name != "doesn't apply" || it.refusal != why {
					t.Errorf("the inbox says %q, the picker %+v", why, it)
				}
				return
			}
			var here, there []string
			for _, it := range p.Menu.items {
				there = append(there, it.name+"="+it.value)
			}
			for _, l := range lines {
				here = append(here, l.Name+"="+l.Value)
			}
			if !slices.Equal(here, there) {
				t.Errorf("inbox %v, picker %v", here, there)
			}
		})
	}
}
