package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func onlyOnPath(t *testing.T, program string) *deskEnv {
	t.Helper()
	e := newDeskEnv(t)
	dir := t.TempDir()
	if program != "" {
		if err := os.WriteFile(filepath.Join(dir, program), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	setClaudeAvailable(t, false)
	e.m.openSettings(keys.DefaultSettings(), filepath.Join(t.TempDir(), "settings.json"))
	missing := e.client()
	missing.Bin = filepath.Join(dir, "claude")
	e.m.EnableClaude(missing)
	send(e.m, tea.WindowSizeMsg{Width: 80, Height: 30})
	feed(e.m, e.m.agents.StartClaude())
	return e
}

func TestWithNoAgentProgramHomeAndTheListSaySoForEveryProgram(t *testing.T) {
	e := onlyOnPath(t, "")
	list := screenText(e.m)
	e.m.openOverlay(ovHome)
	home := screenText(e.m)
	for where, s := range map[string]string{"list": list, "home": home} {
		if strings.Contains(s, "Claude Code wasn't found") || strings.Contains(s, "not ready") || strings.Contains(s, "Claude sessions") || strings.Count(s, "c is off: an agent program wasn't found on PATH") != 1 {
			t.Errorf("%s:\n%s", where, s)
		}
	}
	for _, k := range programs.All() {
		if !strings.Contains(home, k.Program) {
			t.Errorf("Home does not name %s:\n%s", k.Program, home)
		}
	}
}

func TestWithOneOtherProgramAndNoClaudeCodeCWorksAndHomeSaysSo(t *testing.T) {
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		t.Run(k.Name, func(t *testing.T) {
			e := onlyOnPath(t, k.Program)
			e.m.openOverlay(ovHome)
			if s := screenText(e.m); strings.Contains(s, "c is off") || strings.Contains(s, "not ready") || !strings.Contains(s, "c starts the other programs you have") {
				t.Errorf("Home:\n%s", s)
			}
			e.m.closeOverlay()
			pressC(e.m)
			if s := screenText(e.m); !e.m.agentPickerOpen() || !strings.Contains(s, k.Name) {
				t.Errorf("c: picker %v, notice %q\n%s", e.m.agentPickerOpen(), e.m.notice, s)
			}
		})
	}
}
