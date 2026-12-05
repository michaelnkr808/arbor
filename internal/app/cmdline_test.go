package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// command types ":" then the text then Enter and returns the command Update
// gave back for the Enter.
func command(m *Model, text string) tea.Cmd {
	pressK(m, ":")
	typeText(m, text)
	_, cmd := m.Update(keyNamed("enter"))
	m.View() // as Bubbletea does: a panel opened by the command is drawn before the next key
	return cmd
}

// openSettings presses , (the one way to open Settings) and draws the panel.
func openSettings(m *Model) tea.Cmd {
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(",")})
	m.View()
	return cmd
}

func TestColonQQuits(t *testing.T) {
	for _, text := range []string{"q", "quit"} {
		e := newHomeEnv(t, true, keys.DefaultSettings())
		quit := false
		for _, msg := range messages(command(e.m, text)) {
			if _, ok := msg.(tea.QuitMsg); ok {
				quit = true
			}
		}
		if !quit {
			t.Errorf(":%s did not quit", text)
		}
	}
}

func TestColonUnknownCommandsAndEmptyLine(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	command(m, "frobnicate now")
	if m.notice != "Unknown command: frobnicate now" {
		t.Errorf("notice = %q", m.notice)
	}
	if !strings.Contains(barOf(m), "Unknown command: frobnicate now") {
		t.Errorf("bar = %q", barOf(m))
	}
	m.notice = ""
	command(m, "")
	command(m, "   ")
	if m.notice != "" || m.line.open() {
		t.Errorf("an empty line should do nothing: notice %q open %v", m.notice, m.line.open())
	}
	// The command word is checked whole: a word that only starts like a real command is unknown.
	goView(m, common.ViewAgents)
	command(m, "taskss")
	if m.view != common.ViewAgents || !strings.HasPrefix(m.notice, "Unknown command") {
		t.Errorf("view %v notice %q", m.view, m.notice)
	}
}

// :project NAME goes to that project on the list, with -session too: it
// switches nothing, so nothing is refused.
func TestColonProjectGoesToTheProjectOnTheList(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	e.m.sessionOverride = true
	was := e.m.project.ID
	command(e.m, "project "+e.b.Name)
	if strings.Contains(e.m.notice, "-session") || e.m.project.ID != was {
		t.Errorf("notice %q, window's project %q", e.m.notice, e.m.project.ID)
	}
	if row, ok := e.m.agents.CursorRow(); !ok || !row.Head || row.ProjectID != e.b.ID {
		t.Errorf("the cursor is on %+v, want %s's heading", row, e.b.Name)
	}
}

// ---- the switcher and the pickers ----

func TestSwitcherTakesMotions(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	command(m, "project")
	if !m.switcherOpen() {
		t.Fatal("o did not open the switcher")
	}
	last := len(m.switcher.projects) - 1
	pressK(m, "g", "g")
	if m.switcher.cursor != 0 {
		t.Errorf("gg: %d", m.switcher.cursor)
	}
	pressK(m, "G")
	if m.switcher.cursor != last {
		t.Errorf("G: %d, want %d", m.switcher.cursor, last)
	}
	pressK(m, "g", "g", "j", "j") // rows move one by one
	if m.switcher.cursor != min(2, last) {
		t.Errorf("j j: %d", m.switcher.cursor)
	}
	pressK(m, "ctrl+u")
	if m.switcher.cursor != 0 {
		t.Errorf("ctrl+u: %d", m.switcher.cursor)
	}
	pressK(m, "ctrl+d")
	if m.switcher.cursor != last {
		t.Errorf("ctrl+d: %d, want %d", m.switcher.cursor, last)
	}
	if m.view != common.ViewAgents {
		t.Errorf("a digit in the switcher changed the view to %v", m.view)
	}
	// h does nothing; esc closes.
	pressK(m, "h")
	if !m.switcherOpen() {
		t.Error("h closed the switcher")
	}
	// l is enter: go to the selected project on the list.
	pressK(m, "g", "g")
	want := m.switcher.projects[m.switcher.cursor]
	was := m.project.ID
	pressK(m, "l")
	row, _ := m.agents.CursorRow()
	if m.switcherOpen() || m.project.ID != was || want.ID != workspace.PersonalID && row.ProjectID != want.ID {
		t.Errorf("l: page %v, window's project %s (was %s), cursor in %q, want %s", m.switcherOpen(), m.project.ID, was, row.ProjectID, want.ID)
	}
}

func TestSwitcherKeepsItsOwnKeysWithVimOff(t *testing.T) {
	e := newHomeEnv(t, true, vimOffSettings())
	command(e.m, "project")
	start := e.m.switcher.cursor // on the open project
	pressK(e.m, "G", "g", "g")
	if e.m.switcher.cursor != start {
		t.Errorf("G or gg moved the switcher with vim off: %d, was %d", e.m.switcher.cursor, start)
	}
	pressK(e.m, "l")
	if !e.m.switcherOpen() {
		t.Error("l acted as enter with vim off")
	}
}

func TestAgentPickerTakesMotions(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	pressC(m)
	if !m.agentPickerOpen() {
		t.Skipf("the agent picker is not available in this setup: %q", m.notice)
	}
	last := len(m.agents.Inner().Picker.Choices) - 1
	pressK(m, "G")
	if m.agents.Inner().Picker.Cursor != last {
		t.Errorf("G: %d, want %d", m.agents.Inner().Picker.Cursor, last)
	}
	pressK(m, "g", "g")
	if m.agents.Inner().Picker.Cursor != 0 {
		t.Errorf("gg: %d", m.agents.Inner().Picker.Cursor)
	}
	pressK(m, "esc")
	if m.agentPickerOpen() {
		t.Error("esc did not close the picker")
	}
}
