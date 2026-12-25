package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var ownModeLines = map[string]string{
	programs.IDClaudeCode:  "Permissions: ask",
	programs.IDCodex:       "Permissions: asks outside its sandbox",
	programs.IDOpenCode:    "Permissions: OpenCode does not ask before it edits files or runs commands",
	programs.IDGrok:        "Permissions: its own mode (auto-review)",
	programs.IDAntigravity: "Permissions: edits without asking",
	programs.IDMuse:        "Permissions: its own mode (auto-review)",
}

func ownModeRig(t *testing.T) *startRig {
	t.Helper()
	dir := t.TempDir()
	for _, k := range programs.All() {
		if err := os.WriteFile(filepath.Join(dir, k.Program), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return pinPickerRig(t)
}

func checkOwnMode(t *testing.T, s *State, k programs.Kind) {
	t.Helper()
	at := lineIndex(t, s, "Permissions: ")
	line := s.pickerView().Choices[at]
	if line.Name != ownModeLines[k.ID] {
		t.Errorf("%s: %q, want %q", k.Name, line.Name, ownModeLines[k.ID])
	}
	for _, cursor := range []int{0, at} {
		s.agents.Picker.Cursor = cursor
		screen := ansi.Strip(ui.RenderAgentPicker(s.pickerView(), 80, 24))
		if k.ID != programs.IDOpenCode && !strings.Contains(screen, line.Name) {
			t.Errorf("%s: the line is cut at 80 columns:\n%s", k.Name, screen)
		}
		if !k.IsClaudeCode() && strings.Contains(screen, "ask/skip") {
			t.Errorf("%s: the keys say it asks:\n%s", k.Name, screen)
		}
		if line.Detail != "" && k.ID != programs.IDOpenCode && !strings.Contains(screen, line.Detail) {
			t.Errorf("%s: the detail %q is cut at 80 columns:\n%s", k.Name, line.Detail, screen)
		}
	}
}

func TestThePickerSaysWhatEachProgramReallyDoes(t *testing.T) {
	for _, k := range programs.All() {
		r := ownModeRig(t)
		toProgram(t, r.s, k.Name)
		checkOwnMode(t, r.s, k)
	}
}

func TestThePickerSaysItForAnIdentityOfEachProgram(t *testing.T) {
	for _, k := range programs.All() {
		r := ownModeRig(t)
		p := r.s.agents.Picker
		p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Ix", Kind: workspace.RoleAgent, Backend: k.ID}))
		p.chooseIdentity(len(p.Identities) - 1)
		r.s.syncPicker(p)
		checkOwnMode(t, r.s, k)
	}
}

func TestAnIdentityWithNoProgramPickedIsNotSaidToAsk(t *testing.T) {
	r := ownModeRig(t)
	p := r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Ax", Kind: workspace.RoleAgent}))
	p.chooseIdentity(len(p.Identities) - 1)
	r.s.syncPicker(p)
	if !p.unpicked() {
		t.Fatal("the identity has a program")
	}
	if got := p.Choices[lineIndex(t, r.s, "Permissions: ")].Label(); got != "Permissions: after the program" {
		t.Errorf("%q", got)
	}
}

func TestAnIdentitysOwnPermissionModeIsNotSaidToAsk(t *testing.T) {
	for mode, want := range map[string]string{"auto": "auto mode", "acceptEdits": "acceptEdits mode", "dontAsk": "dontAsk mode", "plan": "plan mode", "manual": "ask"} {
		r := ownModeRig(t)
		p := r.s.agents.Picker
		p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Ax", Kind: workspace.RoleAgent, Backend: programs.IDClaudeCode, Permission: mode}))
		p.chooseIdentity(len(p.Identities) - 1)
		r.s.syncPicker(p)
		if got := p.Choices[lineIndex(t, r.s, "Permissions: ")].Label(); got != "Permissions: "+want {
			t.Errorf("%s: %q", mode, got)
		}
		for _, cursor := range []int{0, lineIndex(t, r.s, "Permissions: ")} {
			p.Cursor = cursor
			if screen := ansi.Strip(ui.RenderAgentPicker(r.s.pickerView(), 80, 24)); !strings.Contains(screen, "Tab "+want+"/skip") {
				t.Errorf("%s: the keys do not say %q:\n%s", mode, want+"/skip", screen)
			}
		}
		press(r.s, "tab")
		if got := p.Choices[lineIndex(t, r.s, "Permissions: ")].Label(); got != "Permissions: skip" {
			t.Errorf("%s after Tab: %q", mode, got)
		}
	}
}
