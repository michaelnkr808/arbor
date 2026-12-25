package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheRemotePickerSaysWhatEachProgramReallyDoesWhenTheFarSideSentNoLine(t *testing.T) {
	want := map[string]string{
		programs.IDClaudeCode:  "ask",
		programs.IDCodex:       "asks outside its sandbox",
		programs.IDOpenCode:    "does not ask",
		programs.IDGrok:        "its own mode (auto-review)",
		programs.IDAntigravity: "edits without asking",
		programs.IDMuse:        "its own mode (auto-review)",
	}
	for _, k := range programs.All() {
		g := newGuardScene(t, false)
		c := studioChoices()
		c.Programs = []machines.ActProgram{{Word: k.Program, Name: k.Name, Models: []machines.ActLine{{Name: "default"}}, Efforts: map[string][]machines.ActLine{"": {{Name: "default"}}}}}
		c.Opening = k.Program
		stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
			return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "x", Start: c}, nil
		})
		g.pressOn(t, alphaRow, "c")
		if screen := ansi.Strip(g.m.View()); !strings.Contains(screen, "Permissions: "+want[k.ID]+" (set on studio)") {
			t.Errorf("%s: want %q in\n%s", k.Name, want[k.ID], screen)
		}
	}
}
