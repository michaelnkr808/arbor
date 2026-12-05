package app

import (
	"path/filepath"
	"testing"

	"github.com/charmbracelet/bubbles/cursor"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// newSettingsModel builds a model with the settings enabled, saved in a temp
// dir.
func newSettingsModel(t *testing.T) (*Model, string) {
	t.Helper()
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	m := newHomeModel(t, keys.DefaultSettings(), settingsPath)
	send(m, tea.WindowSizeMsg{Width: 120, Height: 30})
	return m, settingsPath
}

// typeText sends each character as its own key press.
func typeText(m *Model, s string) {
	for _, r := range s {
		send(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func TestOnlyInputMessagesGoToTheSwitcherInput(t *testing.T) {
	type streamMsg struct{} // stands in for any other message
	if isInputMsg(streamMsg{}) {
		t.Error("a stream message must not be claimed by a text input")
	}
	if !isInputMsg(cursor.BlinkMsg{}) {
		t.Error("cursor blink should go to the text input")
	}
}

// The :keys word is gone with the key screen: the palette no longer knows it.
func TestTheKeysWordIsGone(t *testing.T) {
	for _, c := range paletteCmds {
		if c.name == "keys" {
			t.Fatal("the palette still has a keys word")
		}
	}
	if remotePaletteWords["keys"] {
		t.Error("the remote guard still lists keys")
	}
	m := newTestModel(t)
	command(m, "keys")
	if m.notice != "Unknown command: keys" {
		t.Errorf("notice = %q", m.notice)
	}
}
