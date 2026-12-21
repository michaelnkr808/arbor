package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestWithoutClaudeCodeAnIdentityOfAnInstalledProgramAsksForItsName(t *testing.T) {
	for _, c := range []struct{ name, backend string }{{"Gx", "grok"}, {"Cx", "codex"}} {
		t.Run(c.name, func(t *testing.T) {
			e := newDeskEnv(t)
			for _, program := range []string{"grok", "codex", "opencode"} {
				if err := os.WriteFile(filepath.Join(e.dir, program), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			e.desk.CodexBin = filepath.Join(e.dir, "codex")
			e.desk.ClaudeBin = filepath.Join(e.dir, "nope")
			e.writeRole(t, c.name+".md", "---\nname: "+c.name+"\nkind: agent\nbackend: "+c.backend+"\n---\nYou are "+c.name+".\n")
			missing := e.client()
			missing.Bin = filepath.Join(e.dir, "nope")
			e.m.EnableClaude(missing)
			t.Setenv("PATH", e.dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
			pickRole(t, e.m, c.name)
			if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
				t.Fatalf("no name question: notice %q", e.m.notice)
			}
			e.m.agents.Inner().Prompt.Input.SetValue("ag")
			feed(e.m, pressCmd(e.m, "ctrl+f"))
			calls := e.tmuxCallsNamed(t, "new-session")
			if len(calls) != 1 || !strings.Contains(strings.Join(calls[0], " "), filepath.Join(e.dir, c.backend)) {
				t.Errorf("starts %q, notice %q", calls, e.m.notice)
			}
		})
	}
}
