package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

var permissionAnswers = map[string]string{"permission": "permission: auto\n", "skip": "skip_permissions: true\n", "both": "permission: auto\nskip_permissions: true\n", "neither": ""}

type pickedStart struct {
	label, detail, command string
	tagged                 bool
	call                   []string
}

func startPicked(t *testing.T, k programs.Kind, lines string, settingSkips bool, tabs int) pickedStart {
	t.Helper()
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
	if settingSkips {
		set := keys.DefaultSettings()
		set.DefaultPermissions = keys.PermissionsSkip
		e.m.keys = newKeySetup(&settingsview.State{Settings: set})
	}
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
	for range tabs {
		press(e.m, "tab")
	}
	var out pickedStart
	out.label, out.detail = line(t, e.m, "Permissions")
	_, out.command = line(t, e.m, "Command")
	first := e.m.agents.PickerView().Choices[0]
	out.tagged = first.Skip || strings.Contains(first.Name, "skip perms")
	e.m.agents.Inner().Picker.Cursor = 0
	press(e.m, "enter")
	if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
		t.Fatalf("no name question: notice %q", e.m.notice)
	}
	e.m.agents.Inner().Prompt.Input.SetValue("oneword")
	_ = e.m.View()
	feed(e.m, pressCmd(e.m, "ctrl+f"))
	for _, c := range e.tmuxCallsNamed(t, "new-session") {
		if slices.Contains(c, "oneword") {
			out.call = c
		}
	}
	if out.call == nil {
		t.Fatalf("nothing started: %q", e.m.notice)
	}
	return out
}

func TestThePickerSaysWhatTheStartCarriesForEveryChoiceOfTab(t *testing.T) {
	for _, k := range programs.All() {
		for name, lines := range permissionAnswers {
			for _, settingSkips := range []bool{false, true} {
				for tabs := range 3 {
					t.Run(fmt.Sprintf("%s/%s/setting skips %v/%d tabs", k.Name, name, settingSkips, tabs), func(t *testing.T) {
						got, l := startPicked(t, k, lines, settingSkips, tabs), k.Launch()
						hasMode, tabbed := strings.HasPrefix(lines, "permission"), tabs%2 == 1
						want := name == "skip" || hasMode && tabbed || !hasMode && settingSkips != tabbed
						want = want && l.SkipFlag != ""
						skips := l.SkipFlag != "" && slices.Contains(got.call, l.SkipFlag)
						if skips != want || got.tagged != want || strings.Contains(got.label, "Permissions: skip") != want || l.SkipFlag != "" && strings.Contains(got.command, l.SkipFlag) != want {
							t.Errorf("sent skip %v, tag %v, line %q, command %q, want %v", skips, got.tagged, got.label, got.command, want)
						}
						wantMode := hasMode && k.Has(programs.PermissionModes) && !want
						at := slices.Index(got.call, "--permission-mode")
						if sent := at >= 0 && got.call[at+1] == "auto"; sent != wantMode || at >= 0 && !wantMode || strings.Contains(got.label, "auto mode") != wantMode || strings.Contains(got.command, "--permission-mode auto") != wantMode {
							t.Errorf("sent auto %v, line %q, command %q, want %v", sent, got.label, got.command, wantMode)
						}
						if says, want := strings.Contains(got.detail, "reaches Claude Code only"), hasMode && !k.Has(programs.PermissionModes) && !want; says != want {
							t.Errorf("says the mode stays with Claude Code: %v, want %v (%q)", says, want, got.detail)
						}
					})
				}
			}
		}
	}
}
