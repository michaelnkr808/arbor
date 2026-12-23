package app

import (
	"testing"
)

func TestWithoutClaudeCodeAutopilotIsNotRefusedForAnotherProgramsAgent(t *testing.T) {
	for what, build := range map[string]func(t *testing.T) (*deskEnv, string){
		"codex": func(t *testing.T) (*deskEnv, string) {
			c := newCodexCloseEnv(t)
			return c.deskEnv, c.name
		},
		"opencode": func(t *testing.T) (*deskEnv, string) {
			c := newOCCloseEnv(t)
			return c.deskEnv, c.name
		},
	} {
		t.Run(what, func(t *testing.T) {
			e, name := build(t)
			otherProgramOnPath(t)
			t.Cleanup(hideClaude(t, e.bin))
			e.poll(t)
			e.poll(t)
			if !e.m.agents.ClaudeListUnknown() {
				t.Fatal("the Claude list is known")
			}
			selectAgent(t, e.m, name)
			command(e.m, "autopilot 8am")
			if e.m.notice == claudeUnknownRefusal {
				t.Errorf("%s was refused for Claude", what)
			}
		})
	}
}
