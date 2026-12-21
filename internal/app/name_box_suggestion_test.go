package app

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func nameBoxOpen(t *testing.T) (*deskEnv, string) {
	t.Helper()
	e := newDeskEnv(t)
	pressC(e.m)
	e.m.agents.Inner().Picker.Cursor = 0
	press(e.m, "enter")
	p := e.m.agents.Inner().Prompt
	if p.Stage != agentsview.StageAgentName {
		t.Fatalf("no name question: %q", e.m.notice)
	}
	if p.Input.Value() == "" {
		t.Fatal("no suggested name")
	}
	return e, p.Input.Value()
}

func nameBoxValue(e *deskEnv) string { return e.m.agents.Inner().Prompt.Input.Value() }

func TestTypingReplacesTheSuggestedName(t *testing.T) {
	e, _ := nameBoxOpen(t)
	typeText(e.m, "fix-greeting")
	if got := nameBoxValue(e); got != "fix-greeting" {
		t.Errorf("the box reads %q, want fix-greeting", got)
	}
}

func TestAPasteReplacesTheSuggestedName(t *testing.T) {
	e, _ := nameBoxOpen(t)
	e.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("pasted-name"), Paste: true})
	if got := nameBoxValue(e); got != "pasted-name" {
		t.Errorf("the box reads %q, want pasted-name", got)
	}
}

func TestEditingKeysKeepTheSuggestionEditable(t *testing.T) {
	for _, key := range []string{"backspace", "left", "ctrl+a", "ctrl+e"} {
		e, sug := nameBoxOpen(t)
		press(e.m, key)
		typeText(e.m, "x")
		got := nameBoxValue(e)
		if len(got) < len(sug) || got == "x" {
			t.Errorf("after %s the typed letter replaced the suggestion: %q (was %q)", key, got, sug)
		}
	}
}

func TestEnterKeepsTheSuggestedName(t *testing.T) {
	e, sug := nameBoxOpen(t)
	if got := nameBoxValue(e); got != sug {
		t.Fatalf("the box reads %q", got)
	}
	press(e.m, "enter")
	if e.m.agents.Inner().Prompt.Stage == agentsview.StageAgentName && e.m.notice != "" {
		t.Errorf("enter on the suggestion did not go on: %q", e.m.notice)
	}
}
