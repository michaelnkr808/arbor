package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestWithoutClaudeCodeTheBottomLineSaysCStartsTheOtherPrograms(t *testing.T) {
	e := newDeskEnv(t)
	if err := os.WriteFile(filepath.Join(e.dir, "grok"), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", e.dir)
	setClaudeAvailable(t, false)
	e.m.openSettings(keys.DefaultSettings(), filepath.Join(t.TempDir(), "settings.json"))
	missing := e.client()
	missing.Bin = filepath.Join(e.dir, "nope")
	e.m.EnableClaude(missing)
	send(e.m, tea.WindowSizeMsg{Width: 160, Height: 45})
	pollOn(t, e.m)
	for _, where := range []string{"list", "home"} {
		if where == "home" {
			e.m.openOverlay(ovHome)
		}
		s := screenText(e.m)
		if !strings.Contains(s, "c starts the other programs you have") {
			t.Errorf("%s does not say c starts the other programs:\n%s", where, s)
		}
		if strings.Contains(s, "Claude Code is not ready") {
			t.Errorf("%s still says Claude Code is not ready:\n%s", where, s)
		}
	}
	setClaudeAvailable(t, true)
	e.m.EnableClaude(e.client())
	pollOn(t, e.m)
	e.m.closeOverlay()
	if s := screenText(e.m); strings.Contains(s, "Claude Code is not ready") || strings.Contains(s, "wasn't found on PATH") {
		t.Errorf("claude is back and the screen still says it is missing:\n%s", s)
	}
}
