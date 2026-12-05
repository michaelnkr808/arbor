package agentsview

import (
	"context"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Enter after any pop-up must start the agent as set up (the name question),
// never reach the background session's task question.

func pickerRig(t *testing.T) (*State, *fakeHost) {
	t.Helper()
	r := newStartRig(t)
	s, h := r.s, r.h
	c := claudecode.New()
	c.Bin = "/usr/bin/true"
	s.claude = c
	s.agents.Ctx = context.Background()
	h.stages = nil
	s.openPickerFor(startTarget{})
	p := s.agents.Picker
	if p == nil {
		t.Fatalf("picker did not open: %q", h.notice)
	}
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "lab-b-planning", Kind: workspace.RoleAgent, Backend: workspace.BackendClaudeCode}))
	// the full list, with the cursor on the line named
	press(s, "j", "enter") // more... (the line under the default row)
	return s, h
}

func press(s *State, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = enterPress
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		s.HandlePickerKey(msg)
	}
}

func wantNameQuestion(t *testing.T, s *State, h *fakeHost) {
	t.Helper()
	press(s, "enter")
	if len(h.stages) == 0 || h.stages[len(h.stages)-1] != StageAgentName {
		t.Fatalf("Enter did not open the name question: stages %v notice %q", h.stages, h.notice)
	}
}

func TestEnterAfterIdentityPopupAsksName(t *testing.T) {
	s, h := pickerRig(t)
	press(s, "j", "enter") // Identity line, open the pop-up
	press(s, "j", "enter") // the first identity (lab-b-planning), pick it
	wantNameQuestion(t, s, h)
}

func TestEnterAfterModelAndEffortPopupAsksName(t *testing.T) {
	for _, downs := range []int{2, 3} { // Model, Effort
		s, h := pickerRig(t)
		for i := 0; i < downs; i++ {
			press(s, "j")
		}
		press(s, "enter", "j", "enter")
		wantNameQuestion(t, s, h)
	}
}

func TestEnterAfterEscFromPopupAsksName(t *testing.T) {
	s, h := pickerRig(t)
	press(s, "j", "enter", "esc")
	wantNameQuestion(t, s, h)
}

func TestEnterAfterNewIdentityAsksName(t *testing.T) {
	s, h := pickerRig(t)
	press(s, "j", "enter")
	s.agents.Picker.Menu.cursor = len(s.agents.Picker.Menu.items) - 1 // New identity...
	press(s, "enter")
	na := s.agents.NewAgent
	if na == nil {
		t.Fatalf("no new identity started: %q", h.notice)
	}
	// the editor is closed with an error: the picker comes back as it was
	s.handleNewAgentEdited(NewAgentEditedMsg{Err: context.Canceled})
	if s.agents.Picker == nil {
		t.Fatal("picker did not come back")
	}
	wantNameQuestion(t, s, h)
}
