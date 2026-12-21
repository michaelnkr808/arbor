package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/settingsview"
)

func TestMCPAddBoxTakesAPasteWholeAndTheFooterSaysSo(t *testing.T) {
	e := settingsEnv(t)
	m := e.m
	goTab(t, m, settingsview.TabMCP)
	m.View()
	if bar := bottomLine(m); !strings.Contains(bar, "a add") || !strings.Contains(bar, "/ search") {
		t.Fatalf("footer on the MCP list: %q", bar)
	}
	send(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("dyqj"), Paste: true})
	if m.keys.CapturesKeys() || m.one.overlay != ovSettings {
		t.Fatal("a paste on the list ran as keys")
	}
	pressK(m, "a")
	m.View()
	if !m.keys.MCPAddOpen() || m.keys.CanSearch() {
		t.Fatal("a did not open the box, or / would still open the search")
	}
	if bar := bottomLine(m); strings.Contains(bar, "/ search") || strings.Contains(bar, ": more") || !strings.Contains(bar, "paste the JSON") || !strings.Contains(bar, "Esc cancels") {
		t.Fatalf("footer while the box is open: %q", bar)
	}
	pressK(m, "/")
	if m.keys.SearchOpen() || m.line.open() {
		t.Fatal("/ did something other than type into the box")
	}
	send(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("{\n  \"x\": {\"command\": \"q\"}\n}\n"), Paste: true})
	if !strings.Contains(pageText(m), "pasted: 4 lines") {
		t.Fatalf("the paste did not arrive whole:\n%s", pageText(m))
	}
	pressK(m, "esc")
	m.View()
	if m.keys.MCPAddOpen() || m.one.overlay != ovSettings {
		t.Fatal("Esc did not close the box alone")
	}
}

func TestMCPAddTailWithAColonDoesNotOpenThePalette(t *testing.T) {
	e := settingsEnv(t)
	m := e.m
	goTab(t, m, settingsview.TabMCP)
	pressK(m, "a")
	pressK(m, "esc")
	pressK(m, ":", "q", "]")
	if m.line.open() || m.keys.Tab() != settingsview.TabMCP {
		t.Fatalf("a key of the tail acted: palette open %v, tab %v", m.line.open(), m.keys.Tab())
	}
}
