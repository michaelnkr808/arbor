package app

import (
	"context"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudeagents"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is where the shell and the Settings page meet. The page itself lives in internal/settingsview.
// Here are the Host it asks questions of (settingsHost), the shell's switches
// that call into it, one function per switch, and the few wrappers other
// views still use by their old names (toggleProvider, codexCheckCmd, Vim and
// so on).

// settingsFields is everything the Settings page keeps in the Model (embedded
// there).
type settingsFields struct {
	keys *keySetup // the settings and the Settings page

	theme themeState // the kitty theme follower (kittytheme.go)

	listWidth int
}

// keySetup is the Settings state as the rest of the shell sees it. It is the
// package's State plus a read-only handle, settings, that the Agents and
// Review code still use by its old name (m.keys.settings). It points at the
// State's own data, so nothing is copied. Delete the handle when those files
// ask the State directly.
type keySetup struct {
	*settingsview.State
	settings *keys.Settings // the State's live settings
}

// newKeySetup wraps a State for the Model.
func newKeySetup(st *settingsview.State) *keySetup {
	return &keySetup{State: st, settings: &st.Settings}
}

// settingsHost is the Model as the Settings page sees it (settingsview.Host).
type settingsHost struct{ m *Model }

func (m *Model) settingsHost() settingsHost { return settingsHost{m} }

// Workspace is the Arbor home's files.
func (h settingsHost) Workspace() settingsview.Workspace { return h.m.ws }

func (h settingsHost) UserHome() string { return h.m.userHome }

func (h settingsHost) Notice(text string) { h.m.notice = text }

func (h settingsHost) AddNotice(text string) { h.m.AddNotice(text) }

func (h settingsHost) Layout() (int, int) {
	_, rightW, paneH := h.m.layout()
	return rightW, paneH
}

func (h settingsHost) ShowView(v common.ViewKind) { h.m.showView(v) }

func (h settingsHost) ResetMotion() { h.m.motion = motionState{} }

func (h settingsHost) ReloadNotifyConfig() { h.m.reloadNotifyConfig() }

func (h settingsHost) HookLastWords() map[string]string { return h.m.HookLastWords() }

var _ settingsview.MCPCopyHost = settingsHost{}

var _ settingsview.HelperHost = settingsHost{}

func (h settingsHost) HelperAnswers() workspace.HelperAnswers { return h.m.agents.HelperAnswers() }

// CopyText copies a line to the tmux buffer, and to the clipboard when tmux's
// set-clipboard allows (tmuxdesk CopyText), for the MCP tab's add lines.
func (h settingsHost) CopyText(text string) string {
	desk := h.m.agents.Desk()
	if desk == nil || !desk.InTmux() {
		return "Arbor can't copy here: it is not running in tmux"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := desk.CopyText(ctx, text); err != nil {
		return "Could not copy: " + common.CleanLine(err.Error(), 100)
	}
	return "Copied to the tmux buffer (and the clipboard, when tmux's set-clipboard is on)"
}

var _ settingsview.RoleListsHost = settingsHost{}

func (h settingsHost) RoleLists(k programs.Kind) func() settingsview.RoleLists {
	read := h.m.agents.IdentityLists(k)
	return func() settingsview.RoleLists {
		lists := read()
		out := settingsview.RoleLists{Efforts: map[string][]string{}, OtherEfforts: effortValues(lists.Other)}
		for _, l := range lists.Models {
			switch {
			case l.Dim:
				out.Status = l.Why
			case !l.Other && l.Value != "":
				out.Models = append(out.Models, settingsview.RoleModel{Value: l.Value, Name: l.Name, Detail: l.Detail})
			}
		}
		for model, levels := range lists.Efforts {
			out.Efforts[model] = effortValues(levels)
		}
		return out
	}
}

func effortValues(lines []agentsview.PickerLine) []string {
	var out []string
	for _, l := range lines {
		if !l.Dim && !l.Other && l.Value != "" {
			out = append(out, l.Value)
		}
	}
	return out
}

var _ settingsview.MCPAgentsHost = settingsHost{} // the MCP tab's questions about running agents

// MCPOldAgents are the running Claude agents that keep an old list of
// Arbor's MCP servers (agentsview mcp_old.go), for the MCP tab; fresh works
// out again what each would get now (the list just changed).
func (h settingsHost) MCPOldAgents(fresh bool) []settingsview.MCPAgent {
	var old []agentsview.MCPOldAgent
	if fresh {
		old = h.m.agents.RefreshMCPOld()
	} else {
		old = h.m.agents.MCPOldAgents()
	}
	out := make([]settingsview.MCPAgent, len(old))
	for i, a := range old {
		out[i] = settingsview.MCPAgent{Key: a.Key, Name: a.Name, Project: a.Project, Label: a.Label}
	}
	return out
}

// MCPRestartPlan is what :restart would do now with these agents
// (agentops restart_keys.go).
func (h settingsHost) MCPRestartPlan(keys []string) ([]settingsview.MCPAgent, []settingsview.MCPLeft, string) {
	restart, left, refuse := h.m.tv.PlanRestartKeys(keys)
	picks := make([]settingsview.MCPAgent, len(restart))
	for i, p := range restart {
		picks[i] = settingsview.MCPAgent{Key: p.Key, Name: p.Name}
	}
	out := make([]settingsview.MCPLeft, len(left))
	for i, l := range left {
		out[i] = settingsview.MCPLeft{Name: l.Name, Why: l.Why}
	}
	return picks, out, refuse
}

// MCPRestart restarts exactly these agents now with :restart's steps, and
// when that started, shows the agent list, where the :restart pane follows
// the run.
func (h settingsHost) MCPRestart(restart []settingsview.MCPAgent, gone []settingsview.MCPLeft) tea.Cmd {
	picks := make([]agentops.RestartPick, len(restart))
	for i, a := range restart {
		picks[i] = agentops.RestartPick{Key: a.Key, Name: a.Name}
	}
	left := make([]agentops.RestartLeft, len(gone))
	for i, g := range gone {
		left[i] = agentops.RestartLeft{Name: g.Name, Why: g.Why}
	}
	cmd, started := h.m.tv.RestartKeysNow(picks, left)
	if started {
		h.m.showView(common.ViewAgents)
	}
	return cmd
}

// ClaudeAgentFolders are Claude Code's agent folders: the user's own, and the
// folder of the project the Agents cursor is in (cursorProject) when it has
// one (Personal has none). The Identities page only reads them.
func (h settingsHost) ClaudeAgentFolders() []claudeagents.Folder {
	var out []claudeagents.Folder
	if h.m.userHome != "" {
		out = append(out, claudeagents.Folder{Dir: filepath.Join(h.m.userHome, ".claude", "agents")})
	}
	p, ok := h.m.cursorProject()
	if !ok {
		p = h.m.project // a read-only list: the window's own project's agents when the cursor is in none
	}
	if p.Path != "" {
		path := p.Path
		repo := filepath.Join(path, ".claude", "agents")
		// A project that is the home folder would list the same folder twice.
		if len(out) == 0 || filepath.Clean(out[0].Dir) != filepath.Clean(repo) {
			out = append(out, claudeagents.Folder{Dir: repo, InRepo: true})
		}
	}
	return out
}

// openSettings turns on the settings and the Settings page (New runs it).
// The settings are the ones already loaded from settingsPath. If the selected
// provider is not ready (claude missing, Codex not logged in), the status bar
// says so; nothing opens by itself.
func (m *Model) openSettings(settings keys.Settings, settingsPath string) {
	m.keys = newKeySetup(settingsview.New(m.settingsHost(), settings, settingsPath))
	// Arbor starts on the one screen (onescreen.go).
	m.useListWidth(settings)
	m.showView(common.ViewAgents)
	m.homeAtStart() // every launch opens Home (home.go)
}

func (m *Model) useListWidth(settings keys.Settings) {
	m.listWidth = settings.ListWidth
	m.one.pct = settings.ListWidthPercent()
	m.one.chosen = settings.ListWidth > 0
}

func (m *Model) takeSettings() {
	m.keys.TakeSaved(m.settingsHost())
	m.followListWidth()
}

func (m *Model) followListWidth() {
	if m.keys.Settings.ListWidth == m.listWidth {
		return
	}
	was := m.oneShare()
	m.useListWidth(m.keys.Settings)
	if m.oneShare() == was {
		return
	}
	if m.one.widenFor != "" {
		m.agents.RestorePane()
		m.one.widenFor = ""
	}
	m.one.sizedFor = ""
}

// CheckRoles reads the roles once at startup and says in the status line if
// some files can't be used.
func (m *Model) CheckRoles() { settingsview.CheckRoles(m.settingsHost()) }

// editorSetting is the "editor" setting.
func (m *Model) editorSetting() string { return m.keys.Settings.Editor }

// Vim reports whether the "vim" setting is on. The vim-style keys check it
// before acting.
//
// A hand-built keys.Settings (a struct literal, not DefaultSettings) starts
// with vim off, because bool fields start false. Build settings from
// keys.DefaultSettings() when vim should be on.
func (m *Model) Vim() bool { return m.keys.Settings.Vim }

// saveSetting saves one change to the settings (the list's s and < > use it).
func (m *Model) saveSetting(what string, change func(*keys.Settings)) bool {
	defer m.followListWidth()
	return m.keys.SaveSetting(m.settingsHost(), what, change)
}

// codexCheckCmd starts the background Codex login check if one is wanted. The
// Usage section on Home uses it too.
func (m *Model) codexCheckCmd() tea.Cmd { return m.keys.CodexCheckCmd() }

// statusMessage is the one-off notice, or a reminder that the selected
// provider is not ready.
func (m *Model) statusMessage() string {
	if m.notice != "" {
		return m.notice
	}
	if m.flowNote != "" { // a flow's result, until the next key (keepFlowNote)
		return m.flowNote
	}
	if m.home.closeSaid.line != "" {
		return m.home.closeSaid.line
	}
	if m.saveNotice != "" {
		return m.saveNotice
	}
	if note := m.heldNote(); note != "" {
		return note
	}
	if m.logNotice != "" {
		return m.logNotice
	}
	if m.startNotice != "" {
		m.startShown = true
		return m.startNotice
	}
	if m.agents.OnlyOtherPrograms() || m.agents.NoPrograms() {
		return ""
	}
	return m.keys.ReadyNotice()
}

// settingsStart is the Settings group's part of Init: the background Codex
// login check.
func (m *Model) settingsStart() tea.Cmd { return m.codexCheckCmd() }

// settingsAfterKey is what Settings adds after every key press: a Codex login
// check when one is wanted.
func (m *Model) settingsAfterKey() tea.Cmd { return m.codexCheckCmd() }

// settingsAfterUpdate is what Settings adds to the end of every Update: the
// Codex login check the page asked for, once.
func (m *Model) settingsAfterUpdate() tea.Cmd { return m.codexCheckCmd() }

// ---- views.go ----

// settingsOnShow runs when the Settings page is shown. arriving is false when
// it was already showing.
func (m *Model) settingsOnShow(arriving bool) {
	if arriving {
		m.keys.Enter(m.settingsHost()) // reads the roles and asks Codex for its login state
	}
}

// settingsKey gives a key to the Settings page. The bool is true when it used it.
func (m *Model) settingsKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	defer m.followListWidth()
	return m.keys.HandleKey(m.settingsHost(), msg)
}

// settingsRightPane draws the right pane while Settings is showing.
func (m *Model) settingsRightPane(width, height int) string {
	return m.keys.Detail(m.settingsHost(), width, height)
}

// settingsLeftBody draws the Settings page's list.
func (m *Model) settingsLeftBody(width, height int) string {
	m.keys.BeforeFrame(m.settingsHost()) // drawn first: the rows of this frame, for both sides (settingsview mcp_old.go)
	m.keys.SetWindowWidth(m.width)
	return m.keys.List(width, height)
}

// ---- motions.go ----

// settingsSideMotion is h and l on the Settings page: they move between the
// tabs. za, zo and zc fold the variants of the role under the cursor on the
// Identities page (they do nothing on the other tabs).
func (m *Model) settingsSideMotion(mo motion) tea.Cmd {
	switch mo.kind {
	case motionLeft:
		m.keys.MoveTab(m.settingsHost(), -1)
	case motionRight:
		m.keys.MoveTab(m.settingsHost(), 1)
	case motionOpenFold:
		m.keys.FoldRole(m.settingsHost(), "o") // za, zo and zc fold the variants on the Identities page
	case motionCloseFold:
		m.keys.FoldRole(m.settingsHost(), "c")
	case motionToggleFold:
		m.keys.FoldRole(m.settingsHost(), "a")
	default:
		// the Settings page has no other horizontal motion
	}
	return nil
}

// settingsOwnsVimKey reports whether vim mode must leave this key to the
// Settings page. On the Identities page n is "new role", even during a search (the
// search ends).
func (m *Model) settingsOwnsVimKey(key string) bool {
	// "/" opens Settings' own search, which finds a setting on any tab; the
	// Identities page keeps the list search.
	if key == "/" && m.view == common.ViewSettings && !m.keys.OnRolesTab() {
		return true
	}
	if key == "n" && m.view == common.ViewSettings && m.keys.OnRolesTab() {
		m.motion.query = ""
		return true
	}
	return false
}

// settingsSuspendsVim reports whether a text box on the Settings page needs
// every key for itself.
func (m *Model) settingsSuspendsVim() bool {
	return m.view == common.ViewSettings && m.keys.CapturesKeys()
}

// ---- update_nav.go ----

// settingsScroll is the wheel over the Settings page's right pane. It shows
// details and nothing else is shown, so there is nothing to scroll.
func (m *Model) settingsScroll(lines int) {}

// settingsOnKey runs at the start of every key press: the user has seen the
// startup notes.
func (m *Model) settingsOnKey() {
	if m.one.overlay != ovHome && m.startShown { // a key on Home keeps the notice until the list is reached
		m.startNotice, m.startShown = "", false
	}
}

// ---- model.go ----

// settingsUpdate handles the messages that belong to Settings. The bool is
// false for any other message.
func (m *Model) settingsUpdate(msg tea.Msg) (tea.Cmd, bool) {
	switch msg.(type) {
	case settingsview.CodexStatusMsg, settingsview.RoleEditedMsg, settingsview.RoleListsMsg, settingsview.MCPMsg:
		return m.keys.Update(m.settingsHost(), msg)
	}
	return nil, false
}

// settingsMotions is the Settings page's rows: the current tab's.
func (m *Model) settingsMotions() motionList {
	l := flatList(m.keys.RowCount(), m.keys.Cursor(), m.keys.RowLabel, m.halfPage())
	l.head = m.keys.RowStartsSection
	return l
}
