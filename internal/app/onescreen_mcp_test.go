package app

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const mcpPaneList = `{"version": 1, "servers": {
  "fs": {"all": true, "server": {"command": "/bin/echo"}},
  "gh": {"all": true, "server": {"type": "http", "url": "https://example.invalid/mcp"}}}}`

func mcpScene(t *testing.T) *keyScene {
	t.Helper()
	was, wasManaged := tmuxdesk.MCPConfigFor, workspace.ManagedMCPPaths
	t.Cleanup(func() { tmuxdesk.MCPConfigFor, workspace.ManagedMCPPaths = was, wasManaged })
	tmuxdesk.MCPConfigFor = func(string, string) string { return "" }
	workspace.ManagedMCPPaths = []string{t.TempDir() + "/managed-mcp.json"}
	sc := oneScene(t, 160, 45)
	if err := os.WriteFile(sc.m.ws.MCPPath(), []byte(mcpPaneList), 0o600); err != nil {
		t.Fatal(err)
	}
	path, _, err := sc.m.ws.MCPConfigFileFor(sc.a.ID)
	if err != nil || path == "" {
		t.Fatalf("no list: %q %v", path, err)
	}
	sc.m.agents.SetMCPRecords(map[string]string{"ag000002": tmuxdesk.MCPPrintOfPath(path)})
	return sc
}

func mcpCursorOn(t *testing.T, m *Model, name string) {
	t.Helper()
	for i := 0; i < 30; i++ {
		press(m, "k")
	}
	for i := 0; i < 30; i++ {
		if row, ok := m.agents.CursorRow(); ok && row.Name == name && !m.one.onPinned {
			return
		}
		press(m, "j")
	}
	t.Fatalf("the cursor never reached %s", name)
}

func TestTheRightPaneNamesTheServersTheAgentWasHanded(t *testing.T) {
	sc := mcpScene(t)
	mcpCursorOn(t, sc.m, "needy")
	screen := oneScreenText(sc.m)
	for _, want := range []string{"MCP servers handed", "fs: handed (Claude Code starts it itself, no status)", "gh: handed (remote, no status; may need a sign-in)", "arbor tools: handed, not connected yet"} {
		if !strings.Contains(screen, want) {
			t.Errorf("no %q:\n%s", want, screen)
		}
	}
	mcpCursorOn(t, sc.m, "bg-one")
	if screen := oneScreenText(sc.m); strings.Contains(screen, "MCP servers handed") {
		t.Errorf("an agent with no record shows MCP lines:\n%s", screen)
	}
}

func TestSAnswersTheSignInNoticeAndIsAnAgentLetterOtherwise(t *testing.T) {
	sc := mcpScene(t)
	m := sc.m
	t.Cleanup(func() { m.agents.SettleSignIn(quitHoldWait) })
	if cmd, ok := m.mcpSignInKey(); ok || cmd != nil {
		t.Fatal("S was taken with no sign-in offered")
	}
	m.agents.TellMCP()
	if want := "gh may need a sign-in in Claude Code: press S"; m.notice != want {
		t.Fatalf("notice %q, want %q", m.notice, want)
	}
	said := m.notice
	cmd, ok := m.oneScreenKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("S")})
	if !ok || cmd == nil {
		t.Fatalf("S did not start the sign-in as a command: %v", ok)
	}
	if m.notice != said {
		t.Fatalf("the sign-in work was done on the screen's thread: %q", m.notice)
	}
	opened, isOpened := cmd().(mcpSignInOpenedMsg)
	if !isOpened {
		t.Fatalf("the command answered with %T", opened)
	}
	m.Update(opened)
	if want := "Sign in inside Claude Code: type /mcp in its pane and pick gh"; m.notice != want {
		t.Fatalf("after S: %q, want %q", m.notice, want)
	}
	m.notice = ""
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("S")})
	if strings.Contains(m.notice, "Sign in inside") {
		t.Fatalf("a second S signed in again: %q", m.notice)
	}
}

func TestSIsTheLabelKeyOnceTheSignInNoticeIsGone(t *testing.T) {
	for name, between := range map[string]func(m *Model){
		"another key": func(m *Model) { press(m, "j") },
		"a new notice": func(m *Model) {
			m.notice = "Saved"
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
		},
	} {
		t.Run(name, func(t *testing.T) {
			sc := mcpScene(t)
			m := sc.m
			t.Cleanup(func() { m.agents.SettleSignIn(quitHoldWait) })
			m.agents.TellMCP()
			if m.notice == "" {
				t.Fatal("no sign-in notice")
			}
			between(m)
			m.notice = ""
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("S")})
			if strings.Contains(m.notice, "Sign in inside") {
				t.Fatalf("S signed in after its notice was gone: %q", m.notice)
			}
		})
	}
}
