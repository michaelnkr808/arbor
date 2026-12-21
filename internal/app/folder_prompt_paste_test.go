package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/ui"
)

func openFolderPrompt(t *testing.T) (*deskEnv, string) {
	t.Helper()
	e := newDeskEnv(t)
	dir := makeFolders(t, "one1", "one2")
	command(e.m, "project")
	press(e.m, "a")
	if e.m.switcher.mode != ui.SwitchAdd {
		t.Fatal("a did not start the folder input")
	}
	e.m.letterHold = true
	return e, dir
}

func sendReads(m *Model, keys ...tea.KeyMsg) {
	var cmds []tea.Cmd
	for _, k := range keys {
		_, c := m.Update(k)
		cmds = append(cmds, c)
	}
	for _, c := range cmds {
		feed(m, c)
	}
}

func TestFolderPromptTabInsideAPasteCompletesNothing(t *testing.T) {
	e, dir := openFolderPrompt(t)
	sendReads(e.m, burst(dir+"/o"), tea.KeyMsg{Type: tea.KeyTab}, burst("ne1"))
	if got := e.m.switcher.input.Value(); got != dir+"/one1" {
		t.Errorf("a tab inside the paste: the prompt holds %q, want %q", got, dir+"/one1")
	}
}

func TestFolderPromptEnterInsideAPasteAddsNothing(t *testing.T) {
	e, dir := openFolderPrompt(t)
	sendReads(e.m, burst(dir+"/one"), tea.KeyMsg{Type: tea.KeyEnter}, burst("1"))
	if e.m.switcher.mode != ui.SwitchAdd || e.m.switcher.input.Value() != dir+"/one1" {
		t.Fatalf("an Enter inside the paste: mode %v, prompt %q", e.m.switcher.mode, e.m.switcher.input.Value())
	}
	if !strings.Contains(e.m.switcher.message, "was not taken as Enter") {
		t.Errorf("message %q", e.m.switcher.message)
	}
}

func TestFolderPromptTabAndEnterAtTheEndOfAReadStillAct(t *testing.T) {
	e, dir := openFolderPrompt(t)
	sendReads(e.m, burst(dir+"/o"), tea.KeyMsg{Type: tea.KeyTab})
	if got := e.m.switcher.input.Value(); got != dir+"/one" {
		t.Fatalf("Tab at the end of the read: the prompt holds %q", got)
	}
	sendReads(e.m, burst("1"), tea.KeyMsg{Type: tea.KeyEnter})
	if e.m.switcher.mode == ui.SwitchAdd {
		t.Errorf("Enter at the end of the read added nothing: %q, %q", e.m.switcher.input.Value(), e.m.switcher.message)
	}
}
