package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The pop-up sits on top of the picker: both boxes are on screen, the screen
// keeps its size, and the pop-up has its own title and hint.
func TestPickerMenuIsDrawnOnTopOfThePicker(t *testing.T) {
	picker := AgentPicker{
		Choices: []PickerChoice{{Name: "Claude Code · sonnet · new worktree"}, {Name: "Identity: none"}, {Name: "Model: sonnet"}, {Name: "Lead"}},
		Cursor:  1, Folder: "~/proj", Perms: true,
		Menu: &PickerMenu{Title: "Identity", Cursor: 1, Choices: []PickerChoice{
			{Name: "none (plain Claude Code)"},
			{Name: "Lead", Detail: "claude code"},
			{Name: "└ Research lead", Detail: "variant of Lead"},
			{Name: "Broken", Dim: true, Detail: "edit the role's prompt first"},
		}, Note: "Broken: edit the role's prompt first"},
	}
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		out := ansi.Strip(RenderAgentPicker(picker, size[0], size[1]))
		lines := strings.Split(out, "\n")
		if len(lines) != size[1] {
			t.Errorf("%dx%d: %d rows", size[0], size[1], len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > size[0] {
				t.Errorf("%dx%d: row too wide: %q", size[0], size[1], l)
			}
		}
		for _, want := range []string{" Start an agent ", " Identity ", "└ Research lead", "variant of Lead", "Broken", "Esc back", "Identity: none"} {
			if !strings.Contains(out, want) {
				t.Errorf("%dx%d: missing %q:\n%s", size[0], size[1], want, out)
			}
		}
	}
	// without a pop-up the picker is just the picker
	picker.Menu = nil
	if out := ansi.Strip(RenderAgentPicker(picker, 80, 24)); strings.Contains(out, " Identity ") {
		t.Errorf("a pop-up was drawn with no Menu:\n%s", out)
	}
}

func TestPickerMenuAsksForATextWhenTyping(t *testing.T) {
	picker := AgentPicker{
		Choices: []PickerChoice{{Name: "Claude Code · sonnet · new worktree"}}, Folder: "~/proj",
		Menu: &PickerMenu{Title: "Model", Typing: true, Prompt: "Full model name", Input: "> my-model", Note: "Not a model name"},
	}
	out := ansi.Strip(RenderAgentPicker(picker, 80, 24))
	for _, want := range []string{" Model ", "Full model name", "> my-model", "Not a model name", "↵ use it"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

// The filing picker ("m") replaces the title and the "Start in" line with its
// own: the subtitle must be drawn, not lost.
func TestPickerTitleAndSubtitleAreDrawn(t *testing.T) {
	out := ansi.Strip(RenderAgentPicker(AgentPicker{
		Title: "File under a project", Subtitle: "worker-2 works in ~/scratch",
		Choices: []PickerChoice{{Name: "alpha"}}, Folder: "~/proj",
	}, 80, 24))
	for _, want := range []string{" File under a project ", "worker-2 works in ~/scratch"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Start an agent") {
		t.Errorf("the default title is still drawn:\n%s", out)
	}
}
