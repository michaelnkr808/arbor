package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestAMuseCodeIdentityStartsWithAndWithoutClaudeCode(t *testing.T) {
	for _, claude := range []bool{true, false} {
		e := newDeskEnv(t)
		if err := os.WriteFile(filepath.Join(e.dir, "muse"), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		e.writeRole(t, "mx.md", "---\nname: Mx\nkind: agent\nbackend: muse\n---\nYou are Mx.\n")
		if !claude {
			missing := e.client()
			missing.Bin = filepath.Join(e.dir, "nope")
			e.m.EnableClaude(missing)
			e.desk.ClaudeBin = missing.Bin
		}
		t.Setenv("PATH", e.dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
		pickRole(t, e.m, "Mx")
		if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
			t.Fatalf("claude %v: no name question: notice %q", claude, e.m.notice)
		}
		e.m.agents.Inner().Prompt.Input.SetValue("mx")
		feed(e.m, pressCmd(e.m, "ctrl+f"))
		calls := e.tmuxCallsNamed(t, "new-session")
		if len(calls) != 1 || !strings.Contains(strings.Join(calls[0], " "), filepath.Join(e.dir, "muse")+" -- You are Mx.") {
			t.Errorf("claude %v: starts %q, notice %q", claude, calls, e.m.notice)
		}
	}
}
