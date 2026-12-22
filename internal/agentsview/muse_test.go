package agentsview

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func museOnPath(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "muse"), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
}

func TestTheProgramLineOffersMuseCodeOnlyWhenItIsInstalled(t *testing.T) {
	museOnPath(t)
	r := pinPickerRig(t)
	if got := programCycle(t, r.s, 5); got != "Claude Code|Codex|OpenCode|Muse Code|Claude Code" {
		t.Errorf("installed: %s", got)
	}
	grokOnPath(t, false)
	r = pinPickerRig(t)
	if got := programCycle(t, r.s, 4); got != "Claude Code|Codex|OpenCode|Claude Code" {
		t.Errorf("missing: %s", got)
	}
}

func TestThePickersMuseCodeStartSkipsApprovalOnlyOnSkip(t *testing.T) {
	for _, skip := range []bool{false, true} {
		museOnPath(t)
		r := pinPickerRig(t)
		toProgram(t, r.s, "Muse Code")
		want := "muse"
		if skip {
			press(r.s, "tab")
			want = "muse --disable-approval"
		}
		if d := r.s.pickerView().Choices[lineIndex(t, r.s, "Command")].Detail; d != want {
			t.Errorf("command %q", d)
		}
		o := r.startNamed(t, "mu")
		if o.Program != "muse" || o.SkipPermissions != skip || o.Model != "" || len(o.Args) != 0 || o.PromptFile != "" {
			t.Errorf("options %+v", o)
		}
	}
}

func TestAMuseCodeIdentityGivesItsPromptAsTheLaunchArgument(t *testing.T) {
	museOnPath(t)
	r := pinPickerRig(t)
	prompt := filepath.Join(t.TempDir(), "mu.md")
	if err := os.WriteFile(prompt, []byte("You are Mu.\n\nRead the brief.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.h.resolved = tmuxdesk.StartOptions{Program: "muse", PromptFile: prompt}
	p := r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Mu", Kind: workspace.RoleAgent, Backend: workspace.BackendMuse}))
	p.chooseIdentity(len(p.Identities) - 1)
	r.s.syncPicker(p)
	if got := p.Choices[lineIndex(t, r.s, "Program: ")].Label(); got != "Program: Muse Code" {
		t.Errorf("program line %q", got)
	}
	o := r.startNamed(t, "mu")
	if o.Program != "muse" || o.PromptFile != "" || !slices.Equal(o.Args, []string{"You are Mu.\n\nRead the brief."}) {
		t.Errorf("options %+v", o)
	}
}

func programsOnPath(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return dir
}

func TestAnIdentityLandsOnItsOwnProgramFromEveryPositionWithMuseCodeInstalled(t *testing.T) {
	identities := []struct {
		role    workspace.Role
		program string
		want    string
	}{
		{workspace.Role{Name: "Mx", Kind: workspace.RoleAgent, Backend: workspace.BackendMuse}, "muse", programs.IDMuse},
		{workspace.Role{Name: "Gx", Kind: workspace.RoleAgent, Backend: workspace.BackendGrok}, "grok", programs.IDGrok},
		{workspace.Role{Name: "Cx", Kind: workspace.RoleAgent, Backend: workspace.BackendCodex}, "codex", programs.IDCodex},
		{workspace.Role{Name: "Lx", Kind: workspace.RoleAgent, Backend: workspace.BackendClaudeCode}, "", programs.IDClaudeCode},
	}
	for _, claude := range []bool{true, false} {
		positions := []string{"Claude Code", "Codex", "Grok Build", "Muse Code"}
		if !claude {
			positions = []string{"OpenCode", "Grok Build", "Muse Code"}
		}
		for _, pos := range positions {
			for _, id := range identities {
				if !claude && id.want == programs.IDClaudeCode {
					continue
				}
				dir := programsOnPath(t, "grok", "muse", "opencode", "codex")
				r := pinPickerRig(t)
				if !claude {
					c := claudecode.New()
					c.Bin = filepath.Join(t.TempDir(), "no-claude")
					r.s.claude = c
					r.s.desk.ClaudeBin = c.Bin
					r.s.desk.CodexBin = filepath.Join(dir, "codex")
					r.h.stages = nil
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
				if got := p.Choices[lineIndex(t, r.s, "Program: ")].Label(); got != "Program: "+programs.ByID(want).Name {
					t.Errorf("claude %v, %s, %s: %q", claude, pos, id.role.Name, got)
				}
				if claude {
					if o := r.startNamed(t, "ag"); startedKind(o) != want {
						t.Errorf("claude %v, %s, %s: started %+v", claude, pos, id.role.Name, o)
					}
				}
			}
		}
	}
}
