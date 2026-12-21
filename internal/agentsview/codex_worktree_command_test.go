package agentsview

import (
	"strings"
	"testing"
)

func TestCodexCommandLineShowsTheWorktreeProfile(t *testing.T) {
	cases := []struct {
		name      string
		c         AgentChoice
		has, lack []string
	}{
		{"new worktree", AgentChoice{startProgram: "codex", Where: "new worktree"},
			[]string{`-c sandbox_mode="workspace-write"`, `-c default_permissions="arbor_worktree"`, `permissions.arbor_worktree.extends=":workspace"`, "permissions.arbor_worktree.filesystem={…}"},
			[]string{"--sandbox"}},
		{"project folder", AgentChoice{startProgram: "codex", Where: "project folder"},
			[]string{"--sandbox workspace-write"}, []string{"arbor_worktree"}},
		{"new worktree skip", AgentChoice{startProgram: "codex", Where: "new worktree", PickSkip: true},
			[]string{"--dangerously-bypass-approvals-and-sandbox"}, []string{"arbor_worktree", "--sandbox"}},
	}
	for _, tc := range cases {
		got := tc.c.commandWord()
		for _, w := range tc.has {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q lacks %q", tc.name, got, w)
			}
		}
		for _, w := range tc.lack {
			if strings.Contains(got, w) {
				t.Errorf("%s: %q has %q", tc.name, got, w)
			}
		}
	}
}
