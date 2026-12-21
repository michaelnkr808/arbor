// Package settingsview is the Settings page. The
// idea in plain words: a short list of the choices that used to be hidden in
// settings.json, each changed with one or two keys and saved the moment you
// change it. This package holds their state, their messages, their keys and
// their drawing. The shell (internal/app) only routes keys and messages here and
// answers the few questions in Host.
package settingsview

import (
	"github.com/michaelnkr808/arbor/internal/claudeagents"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Host is what the Settings page asks of the shell. It is small on purpose:
// the page never reads the Model. The state never stores the host; every
// method that needs it takes it as the first argument, so a test can pass a
// fake one.
type Host interface {
	// Workspace is the Arbor home's files (roles, notify.json).
	Workspace() Workspace
	// UserHome is the user's own home folder, to show paths as ~.
	UserHome() string
	// Notice sets the one-off message in the status bar.
	Notice(text string)
	// AddNotice adds a lasting startup note to the status bar.
	AddNotice(text string)
	// Layout is the width and height of the right pane, for sizing text boxes.
	Layout() (width, height int)
	// ShowView switches the left pane to another view (Esc goes Home).
	ShowView(v common.ViewKind)
	// ResetMotion forgets a half-typed vim command, which does not survive a
	// change of tab or of mode.
	ResetMotion()
	// ReloadNotifyConfig tells the live notifier to read notify.json again.
	// The notifier belongs to the Agents state, so the page asks for it
	// instead of reaching in.
	ReloadNotifyConfig()
	// HookLastWords is the last result of each event hook in words, by event
	// word (the Agents state runs the hooks).
	HookLastWords() map[string]string
	// ClaudeAgentFolders are the folders Claude Code's agent files live in:
	// the user's ~/.claude/agents and, with a project open, the project's
	// .claude/agents. The Identities page only reads them.
	ClaudeAgentFolders() []claudeagents.Folder
}

// Workspace is the part of the project's files the page reads and writes:
// the role files and notify.json (with its mute list).
type Workspace interface {
	LoadRoles() ([]workspace.Role, []workspace.RoleProblem, error)
	DeleteRole(file string) error
	// SetRoleField changes one header field of a role file, or refuses with a
	// reason (see workspace.SetRoleField).
	SetRoleField(file, key, value string) (notice string, err error)
	RolesDir() string
	RolePath(file string) string
	// CreateRole makes a role file from the template (see workspace.CreateRole).
	CreateRole(file, name string, kind workspace.RoleKind) error
	// CreateRoleVariant makes a role file with the same header as srcFile
	// under a new name (see workspace.CreateRoleVariant).
	CreateRoleVariant(srcFile, file, name string) error
	// RenameRole moves a role to a new name and file, and updates the
	// variants that named it (see workspace.RenameRole).
	RenameRole(file, newFile, newName string) error
	LoadNotify() (workspace.NotifyConfig, error)
	SaveNotify(cfg workspace.NotifyConfig) error
	UpdateNotify(change func(*workspace.NotifyConfig)) (workspace.NotifyConfig, error)
	SetMuted(name string, muted bool) (workspace.NotifyConfig, error)
	// LoadHooks reads hooks.json; the page only shows it.
	LoadHooks() workspace.HookConfig
	// LoadMCP reads Arbor's MCP list (mcp.json), as a start does.
	LoadMCP() workspace.MCPConfig
	// ChangeMCP is the one way the list is changed, by the MCP tab as by
	// arbor mcp (see workspace.ChangeMCP).
	ChangeMCP(change func(doc *workspace.MCPDoc) error) error
	// ListProjects are the projects, for where a server goes.
	ListProjects() ([]workspace.Project, error)
}
