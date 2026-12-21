package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests cover a role that has both a prompt_file and its own lines (a
// variant): starting it hands Claude Code one generated file, the base file, a
// blank line, then the role's lines.

func TestVariantRoleStartsWithTheCombinedPromptFile(t *testing.T) {
	e, base := roleEnv(t) // writes ~/.claude/lead-prompt.md ("be a lead")
	e.writeRole(t, "research.md", "---\nname: Research lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\nFocus on papers.\n")
	generated := e.ws.RolePromptCopy("research.md")

	// A dry run (the picker's check) says where, and writes nothing.
	opts, problem := e.m.checkAgentStart("Research lead")
	if problem != "" || opts.PromptFile != generated {
		t.Fatalf("check: %q %+v", problem, opts)
	}
	if _, err := os.Stat(generated); err == nil {
		t.Fatal("the picker's check wrote the file")
	}

	// A real start writes base + blank line + the role's own text.
	opts, problem = e.m.resolveAgentStart("Research lead")
	if problem != "" || opts.PromptFile != generated || opts.Program == tmuxdesk.ProgramCodex {
		t.Fatalf("start: %q %+v", problem, opts)
	}
	got, err := os.ReadFile(generated)
	if err != nil || string(got) != "be a lead\n\nFocus on papers.\n" {
		t.Fatalf("generated file = %q, %v", got, err)
	}
	// The base file itself is never touched.
	if data, _ := os.ReadFile(base); string(data) != "be a lead" {
		t.Errorf("the base file changed: %q", data)
	}

	// Edit the base and start again: the new text shows up.
	if err := os.WriteFile(base, []byte("be a better lead\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, problem := e.m.resolveAgentStart("Research lead"); problem != "" {
		t.Fatal(problem)
	}
	got, _ = os.ReadFile(generated)
	if string(got) != "be a better lead\n\nFocus on papers.\n" {
		t.Errorf("after editing the base: %q", got)
	}

	// The generated file lives inside Arbor's home.
	if rel, err := filepath.Rel(e.ws.RolesDir(), generated); err != nil || strings.HasPrefix(rel, "..") {
		t.Errorf("generated file %s is outside the roles folder", generated)
	}
}

func TestVariantRoleWithAMissingBaseIsRefusedAndAPlaceholderStopsTheStart(t *testing.T) {
	e := newDeskEnv(t) // no lead prompt file in the pretend home
	e.writeRole(t, "research.md", "---\nname: Research lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\nFocus on papers.\n")
	_, problem := e.m.resolveAgentStart("Research lead")
	if !strings.Contains(problem, "prompt file ~/.claude/lead-prompt.md was not found") {
		t.Errorf("problem = %q", problem)
	}
	e.leadPrompt(t)
	e.writeRole(t, "research.md", "---\nname: Research lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\n"+workspace.RoleVariantPlaceholder+"\n")
	_, problem = e.m.resolveAgentStart("Research lead")
	if !strings.Contains(problem, "edit the identity's prompt first") {
		t.Errorf("problem = %q", problem)
	}
	// Text typed above the placeholder does not hide it: the line is still there.
	e.writeRole(t, "research.md", "---\nname: Research lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\nFocus on papers.\n\n"+workspace.RoleVariantPlaceholder+"\n")
	_, problem = e.m.resolveAgentStart("Research lead")
	if !strings.Contains(problem, "edit the identity's prompt first") {
		t.Errorf("text above the placeholder: problem = %q", problem)
	}
	// Once the line is gone the same role starts.
	e.writeRole(t, "research.md", "---\nname: Research lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\nFocus on papers.\n")
	if _, problem = e.m.resolveAgentStart("Research lead"); problem != "" {
		t.Errorf("an edited variant was refused: %q", problem)
	}
}
