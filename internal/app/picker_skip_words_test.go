package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func skipWordsRole(name, backend string, skip bool) string {
	text := "---\nname: " + name + "\nkind: agent\nbackend: " + backend + "\n"
	if skip {
		text += "skip_permissions: true\n"
	}
	return text + "---\nYou help.\n"
}

func startRowOf(t *testing.T, k programs.Kind, role string, skipRole, tab bool, width int) (says, carries bool, row string) {
	t.Helper()
	e := newDeskEnv(t)
	for _, p := range programs.All() {
		path := filepath.Join(e.dir, p.Program)
		if p.IsClaudeCode() {
			continue
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.desk.CodexBin = filepath.Join(e.dir, "codex")
	e.desk.OpenCodeConfigDir = t.TempDir()
	t.Setenv("PATH", e.dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if role != "" {
		e.writeRole(t, "r.md", skipWordsRole("Rr", role, skipRole))
	}
	if width == 0 {
		e.m.Update(tea.WindowSizeMsg{Width: 140, Height: 60})
	} else {
		e.m.Update(tea.WindowSizeMsg{Width: width, Height: 60})
	}
	pressC(e.m)
	openMore(e.m)
	if role != "" {
		if note := menuPick(t, e.m, "Identity", "Rr"); note != "" {
			t.Fatalf("Rr was refused: %s", note)
		}
	}
	for i := 0; i < 10; i++ {
		if label, _ := line(t, e.m, "Program"); strings.HasSuffix(label, k.Name) {
			break
		}
		pickerLine(t, e.m, "Program")
		press(e.m, "enter")
	}
	if label, _ := line(t, e.m, "Program"); !strings.HasSuffix(label, k.Name) {
		t.Fatalf("the Program line stays on %q", label)
	}
	if tab {
		press(e.m, "tab")
	}
	first := e.m.agents.PickerView().Choices[0]
	says = strings.Contains(first.Name, "skip perms") || first.Skip
	row = first.Name
	if first.Skip {
		row += " [skip]"
	}
	if screen := ansi.Strip(e.m.View()); width != 0 && says && !strings.Contains(screen, "skip perms") && !strings.Contains(screen, "[skip]") {
		t.Errorf("the drawn row lost the words:\n%s", screen)
	}
	e.m.agents.Inner().Picker.Cursor = 0
	press(e.m, "enter")
	if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
		t.Fatalf("no name question: notice %q", e.m.notice)
	}
	e.m.agents.Inner().Prompt.Input.SetValue("skipword")
	_ = e.m.View()
	feed(e.m, pressCmd(e.m, "ctrl+f"))
	for _, call := range e.tmuxCallsNamed(t, "new-session") {
		if !slices.Contains(call, "skipword") {
			continue
		}
		for _, p := range programs.All() {
			flag := p.Launch().SkipFlag
			if flag != "" && flag != k.Launch().SkipFlag && slices.Contains(call, flag) {
				t.Errorf("started %s with %s", k.Name, flag)
			}
		}
		carries = k.Launch().SkipFlag != "" && slices.Contains(call, k.Launch().SkipFlag)
		return says, carries, row
	}
	t.Fatalf("nothing started: notice %q, calls %q", e.m.notice, e.tmuxCallsNamed(t, "new-session"))
	return says, carries, row
}

func TestTheStartRowSaysSkipExactlyWhenTheStartCarriesTheSkipFlag(t *testing.T) {
	for _, k := range programs.All() {
		other := programs.ByID(programs.IDCodex)
		if k.ID == other.ID {
			other = programs.ByID(programs.IDClaudeCode)
		}
		for _, setup := range []struct {
			name, role string
			skipRole   bool
		}{
			{name: "plain"},
			{name: "own identity", role: k.ID},
			{name: "own identity that skips", role: k.ID, skipRole: true},
			{name: "any-program identity", role: "any"},
			{name: "any-program identity that skips", role: "any", skipRole: true},
			{name: "another program's identity", role: other.ID},
			{name: "another program's identity that skips", role: other.ID, skipRole: true},
		} {
			if setup.skipRole && setup.role == programs.IDOpenCode {
				continue
			}
			for _, tab := range []bool{false, true} {
				name := k.Name + "/" + setup.name
				if tab {
					name += "/skip switch"
				}
				t.Run(name, func(t *testing.T) {
					want := k.Launch().SkipFlag != "" && (tab || setup.skipRole)
					says, carries, row := startRowOf(t, k, setup.role, setup.skipRole, tab, 0)
					if carries != want {
						t.Errorf("the start carries the skip flag: %v, want %v", carries, want)
					}
					if says != carries {
						t.Errorf("the row %q says skip: %v, the start carries the flag: %v", row, says, carries)
					}
				})
			}
		}
		for _, width := range []int{60, 44} {
			t.Run(fmt.Sprintf("%s/narrow %d", k.Name, width), func(t *testing.T) {
				says, carries, row := startRowOf(t, k, "", false, true, width)
				if says != carries {
					t.Errorf("the row %q says skip: %v, the start carries the flag: %v", row, says, carries)
				}
			})
		}
	}
}
