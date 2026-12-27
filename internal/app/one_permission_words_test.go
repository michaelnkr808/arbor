package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestThePickerSaysTheModeTheStartCarries(t *testing.T) {
	for _, k := range programs.All() {
		for name, lines := range map[string]string{"permission": "permission: auto\n", "skip": "skip_permissions: true\n", "both": "permission: auto\nskip_permissions: true\n", "neither": ""} {
			t.Run(k.Name+"/"+name, func(t *testing.T) {
				e := newDeskEnv(t)
				for _, other := range programs.All() {
					if other.IsClaudeCode() {
						continue
					}
					if err := os.WriteFile(filepath.Join(e.dir, other.Program), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				e.desk.CodexBin = filepath.Join(e.dir, "codex")
				e.desk.OpenCodeConfigDir = t.TempDir()
				t.Setenv("PATH", e.dir+string(os.PathListSeparator)+os.Getenv("PATH"))
				e.writeRole(t, "one.md", "---\nname: One\nkind: agent\nbackend: any\n"+lines+"---\nYou help.\n")
				e.m.Update(tea.WindowSizeMsg{Width: 140, Height: 60})
				pressC(e.m)
				openMore(e.m)
				if note := menuPick(t, e.m, "Identity", "One"); note != "" {
					t.Fatal(note)
				}
				for range programs.All() {
					if label, _ := line(t, e.m, "Program"); strings.HasSuffix(label, k.Name) {
						break
					}
					pickerLine(t, e.m, "Program")
					press(e.m, "enter")
				}
				label, detail := line(t, e.m, "Permissions")
				tagged := e.m.agents.PickerView().Choices[0].Skip
				e.m.agents.Inner().Picker.Cursor = 0
				press(e.m, "enter")
				if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
					t.Fatalf("no name question: notice %q", e.m.notice)
				}
				e.m.agents.Inner().Prompt.Input.SetValue("oneword")
				_ = e.m.View()
				feed(e.m, pressCmd(e.m, "ctrl+f"))
				var call []string
				for _, c := range e.tmuxCallsNamed(t, "new-session") {
					if slices.Contains(c, "oneword") {
						call = c
					}
				}
				if call == nil {
					t.Fatalf("nothing started: %q", e.m.notice)
				}
				l := k.Launch()
				skips := l.SkipFlag != "" && slices.Contains(call, l.SkipFlag)
				if want := name == "skip" && l.SkipFlag != ""; skips != want || tagged != want || strings.Contains(label, "Permissions: skip") != want {
					t.Errorf("sent skip %v, tag %v, line %q, want %v", skips, tagged, label, want)
				}
				hasMode := strings.HasPrefix(lines, "permission")
				at := slices.Index(call, "--permission-mode")
				if sent, want := at >= 0 && call[at+1] == "auto", hasMode && k.Has(programs.PermissionModes); sent != want || strings.Contains(label, "auto mode") != want {
					t.Errorf("sent auto %v, line %q, want %v", sent, label, want)
				}
				if got, want := strings.Contains(detail, "reaches Claude Code only"), hasMode && !k.Has(programs.PermissionModes); got != want {
					t.Errorf("says the mode stays with Claude Code: %v, want %v (%q)", got, want, detail)
				}
			})
		}
	}
}
