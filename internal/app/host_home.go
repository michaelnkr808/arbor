package app

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/codexusage"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
)

// This file is where the shell and the usage figure meet. The Codex usage read lives in internal/codexusage. Here
// are the Host it asks questions of (homeHost) and the few names other views
// still use (addProjectNotice and so on).

// homeFields is everything the usage figure keeps in the Model (embedded
// there).
type homeFields struct {
	// Usage for the border figure and :usage. The :usage probe and the agents'
	// usage hook write the Claude figure (usage.go) and a poll writes Codex's windows.
	usage    map[string]llm.UsageWindow // last good Claude window figure by window name, each with SeenAt
	codexUse codexusage.CodexUsage
	// usageProbing is true while a :usage turn runs (usage_probe.go).
	usageProbing  bool
	usageAutoBusy bool
	usageAutoNext time.Time
	usageAutoOK   time.Time
}

// homeHost is the Model as the usage read sees it (codexusage.Host).
type homeHost struct{ m *Model }

func (m *Model) homeHost() homeHost { return homeHost{m} }

func (h homeHost) CurrentView() common.ViewKind { return h.m.view }

// ---- the Settings page, through m.keys ----

// CodexLogin is the state of the Codex login check.
func (h homeHost) CodexLogin() codexusage.CodexLogin {
	k := h.m.keys
	return codexusage.CodexLogin{Known: k.CodexKnown, Why: k.CodexWhy, Chosen: k.Settings.Provider == keys.Codex}
}

// AskCodexCheck notes that Home wants the Codex login checked and starts the
// check.
func (h homeHost) AskCodexCheck() tea.Cmd {
	h.m.keys.CodexWanted = true
	return h.m.codexCheckCmd()
}

// ---- names the other shell files still use ----

// stopCodexUsage cancels a running Codex read and keeps new ones from
// starting. Shutdown calls it.
func (m *Model) stopCodexUsage() { m.codexUse.Stop() }

// addProjectNotice adds the typed folder as a project the way the switcher
// does, and says what happened in the notice. Home is reloaded so the project
// shows there at once. It is what Home's a, ":project add" and adopting an
// agent's folder do.
func (m *Model) addProjectNotice(typed string) folderAdd {
	r := m.addProjectFolder(typed)
	if !r.ok {
		m.notice = r.problem
		return r
	}
	switch {
	case r.warning != "":
		m.notice = "Added " + common.CleanLine(r.project.Name, 40) + ", but: " + r.warning
	case r.existed:
		m.notice = common.CleanLine(r.project.Name, 40) + " is already a project"
	default:
		m.notice = "Added project " + common.CleanLine(r.project.Name, 40)
	}
	return r
}

// statusPrompt is the text that replaces the status bar while a prompt is
// open, or "" when none is.
func (m *Model) statusPrompt() string {
	switch {
	case m.line.open():
		return m.line.view()
	}
	return m.closePrompt() // :close's y/n (close.go)
}

// homeAfterUpdate is what the usage read adds to the end of every Update: the Codex
// usage read when one is due.
func (m *Model) homeAfterUpdate() tea.Cmd {
	return tea.Batch(m.codexUse.Cmd(m.homeHost()), m.usageAutoCmd())
}

// ---- model.go ----

// homeUpdate handles the messages that belong to the usage read. The bool is
// false for any other message.
func (m *Model) homeUpdate(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case codexusage.CodexUsageMsg: // a background Codex rate-limit read answered
		m.codexUse.Handle(msg)
		return nil, true
	}
	return nil, false
}
