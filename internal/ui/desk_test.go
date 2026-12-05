package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestAgentPickerFitsAndShowsTheSkipTag(t *testing.T) {
	picker := AgentPicker{
		Choices: []PickerChoice{{Name: "Claude Code (plain)"}, {Name: "Lead (skip permissions)", Skip: true, Detail: "prompt ~/.claude/lead-prompt.md"}},
		Cursor:  1,
		Folder:  "~/proj",
	}
	out := RenderAgentPicker(picker, 80, 24)
	plain := ansi.Strip(out)
	if !strings.Contains(plain, "Lead (skip permissions) [skip]") {
		t.Errorf("no skip tag:\n%s", plain)
	}
	lines := strings.Split(plain, "\n")
	if len(lines) != 24 {
		t.Errorf("%d lines, want 24", len(lines))
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > 80 {
			t.Errorf("line wider than 80: %q", l)
		}
	}
}
