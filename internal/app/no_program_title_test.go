package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestWithNoAgentProgramTheListTitleSaysSo(t *testing.T) {
	e := onlyOnPath(t, "")
	send(e.m, tea.WindowSizeMsg{Width: 160, Height: 45})
	for look := range 3 {
		if s := oneScreenText(e.m); strings.Contains(s, "looking for your agents") || !strings.Contains(s, "no agent program here") {
			t.Fatalf("look %d:\n%s", look, s)
		}
		feed(e.m, e.m.agents.StartClaude())
	}
}

func TestBeforeTheFirstAnswerTheListTitleIsStillLooking(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			e := newDeskEnv(t)
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, k.Program), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)
			client := e.client()
			client.Bin = filepath.Join(dir, "claude")
			e.m.EnableClaude(client)
			send(e.m, tea.WindowSizeMsg{Width: 160, Height: 45})
			for _, when := range []string{"before the first look", "while it is under way"} {
				if s := oneScreenText(e.m); e.m.agents.Polled() || strings.Contains(s, "no agent program here") || !strings.Contains(s, "looking for your agents") {
					t.Errorf("%s, polled %v:\n%s", when, e.m.agents.Polled(), s)
				}
				if when == "before the first look" && e.m.agents.StartClaude() == nil {
					t.Fatal("no look was started")
				}
			}
		})
	}
}
