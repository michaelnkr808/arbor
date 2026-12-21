package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// "/" on a tab of Settings opens Settings' own search, also with vim mode on
// (where "/" is otherwise the list search). Letters, j and k included, are
// typed into it; Enter goes to the row; Esc closes the box and not the page.
func TestSlashOnSettingsOpensTheSettingSearch(t *testing.T) {
	e := settingsEnv(t)
	m := e.m
	if !m.Vim() {
		t.Fatal("the scene has vim mode off")
	}
	m.View()
	if !strings.Contains(pageText(m), "/ search") {
		t.Errorf("the footer does not name the search:\n%s", pageText(m))
	}
	pressK(m, "/")
	m.View()
	if bar := bottomLine(m); strings.Contains(bar, ": more") || !strings.Contains(bar, "Esc closes search") {
		t.Errorf("footer while the box is open: %q", bar)
	}
	if !m.keys.SearchOpen() || m.line.open() {
		t.Fatalf("search open = %v, list search line open = %v", m.keys.SearchOpen(), m.line.open())
	}
	pressK(m, "a", "c", "c", "e", "n", "t", "j", "k")
	if !strings.Contains(pageText(m), "/ accentjk█") {
		t.Errorf("letters were not typed into the box:\n%s", pageText(m))
	}
	for i := 0; i < 2; i++ {
		pressK(m, "backspace")
	}
	pressK(m, "enter")
	m.View()
	if row, _ := m.keys.Row(); m.keys.SearchOpen() || m.keys.Tab() != settingsview.TabTheme || row != settingsview.RowAccent {
		t.Fatalf("Enter: open=%v tab=%v row=%v", m.keys.SearchOpen(), m.keys.Tab(), row)
	}
	pressK(m, "/", "q")
	pressK(m, "esc")
	if m.keys.SearchOpen() || m.one.overlay != ovSettings {
		t.Errorf("Esc: open=%v overlay=%q, want the box shut and Settings still open", m.keys.SearchOpen(), m.one.overlay.name())
	}
}

// On the Identities page "/" is still the list search.
func TestSlashOnIdentitiesIsStillTheListSearch(t *testing.T) {
	e := settingsEnv(t)
	m := e.m
	goTab(t, m, settingsview.TabRoles)
	pressK(m, "/")
	if m.keys.SearchOpen() || !m.line.open() {
		t.Errorf("Identities: settings search open = %v, list search line open = %v", m.keys.SearchOpen(), m.line.open())
	}
}

// With vim mode off "/" reaches the page directly and does the same.
func TestSlashOnSettingsOpensTheSettingSearchWithVimOff(t *testing.T) {
	e := settingsEnv(t)
	m := e.m
	onRow(m, settingsview.RowVim)
	press(m, " ")
	if m.Vim() {
		t.Fatal("vim is still on")
	}
	pressK(m, "/")
	if !m.keys.SearchOpen() {
		t.Fatal("/ did not open the search with vim off")
	}
	pressK(m, "a", "c", "c", "e", "n", "t")
	pressK(m, "enter")
	if m.keys.SearchOpen() || m.keys.Tab() != settingsview.TabTheme {
		t.Errorf("Enter: open=%v tab=%v", m.keys.SearchOpen(), m.keys.Tab())
	}
}

// On the MCP tab "/" is the settings search too, and it lists the servers.
func TestSlashOnTheMCPTabOpensTheSettingSearch(t *testing.T) {
	e := settingsEnv(t)
	m := e.m
	goTab(t, m, settingsview.TabMCP)
	pressK(m, "/")
	if !m.keys.SearchOpen() || m.line.open() {
		t.Errorf("MCP tab: search open = %v, list search line open = %v", m.keys.SearchOpen(), m.line.open())
	}
}

// The footer names "/ search" only where "/" opens it.
func TestSettingsFooterOffersSearchOnlyWhereSlashOpensIt(t *testing.T) {
	e := settingsEnv(t)
	m := e.m
	m.View()
	if bar := bottomLine(m); !strings.Contains(bar, "/ search") || !strings.Contains(bar, ": more") {
		t.Errorf("plain tab: %q", bar)
	}
	onRow(m, settingsview.RowEditor)
	press(m, "enter") // a text box for the editor setting
	m.View()
	if !m.keys.CapturesKeys() {
		t.Fatal("no text box opened")
	}
	if bar := bottomLine(m); strings.Contains(bar, "/ search") {
		t.Errorf("while a setting is typed: %q", bar)
	}
}
