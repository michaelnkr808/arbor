package settingsview

import (
	"os/exec"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Update handles the messages that belong to Settings. The bool is false for
// any other message.
func (s *State) Update(h Host, msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case CodexStatusMsg: // the background Codex login check answered
		s.HandleCodexStatus(msg)
		return nil, true
	case MCPMsg: // the MCP tab's background work answered (mcp.go)
		switch mcp := msg.msg.(type) {
		case mcpReadMsg: // the read of Claude Code's files
			return s.handleMCPRead(h, mcp), true
		case mcpListChangedMsg: // mcp.json changed elsewhere
			s.handleMCPListChanged(h)
		case mcpAddEnterMsg:
			s.handleMCPAddEnter(h, mcp.seq)
		}
		return nil, true
	case RoleListsMsg:
		s.handleRoleLists(msg)
		return nil, true
	case RoleEditedMsg: // the editor closed on a role file
		s.HandleRoleEdited(h, msg)
		return nil, true
	}
	return nil, false
}

// The methods below let the shell's whole-program tests look at the page
// without the page exporting its fields. They only read, except Cursor,
// TabCursor and RoleInput, which tests use to set things up.

// Tab is the tab that is showing.
func (s *State) Tab() Tab { return s.page.tab }

// TabCursor is the cursor of one tab, kept when you leave it.
func (s *State) TabCursor(t Tab) *int { return &s.page.cursors[t] }

// Editing reports whether a one-line setting is being typed.
func (s *State) Editing() bool { return s.page.editing }

// RoleMode is what the Identities page is doing.
func (s *State) RoleMode() RoleMode { return s.page.roles.mode }

// RoleMessage is the Identities page's plain error or hint.
func (s *State) RoleMessage() string { return s.page.roles.message }

// RoleInput is the text box for the name of a new role.
func (s *State) RoleInput() *textinput.Model { return &s.page.roles.input }

// LastEdit is the editor command most recently handed to Bubbletea.
func (s *State) LastEdit() *exec.Cmd { return s.page.roles.lastEdit }

// Roles are the good role files the Identities page lists.
func (s *State) Roles() []workspace.Role { return s.page.roles.roles }

// Row is the selected settings.json row. The bool is false when the selected
// row is not one.
func (s *State) Row() (SettingRow, bool) { return s.page.row() }

// EditInput is the text box of a one-line setting.
func (s *State) EditInput() *textinput.Model { return &s.page.input }

// ReloadRoles reads the roles folder again and puts the cursor on the named
// file.
func (s *State) ReloadRoles(h Host, selectFile string) { s.reloadRoles(h, selectFile) }
