package settingsview

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudeagents"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests use a fake Host, so they never build the whole program.

// fakeWS is the project's role and notify files, in memory.
type fakeWS struct {
	roles    []workspace.Role
	problems []workspace.RoleProblem
	notify   workspace.NotifyConfig
	hooks    workspace.HookConfig
	dir      string
	// home is an Arbor home for the MCP list and the projects, "" for none
	// (an empty list): the real workspace functions, in a temporary folder.
	home string
	// onChange is called on each ChangeMCP: the tab's one write path.
	onChange func()
}

func (w *fakeWS) LoadMCP() workspace.MCPConfig {
	if w.home == "" {
		return workspace.MCPConfig{}
	}
	return workspace.Open(w.home).LoadMCP()
}
func (w *fakeWS) ChangeMCP(change func(doc *workspace.MCPDoc) error) error {
	if w.home == "" {
		return errors.New("the fake has no Arbor home")
	}
	if w.onChange != nil {
		w.onChange()
	}
	return workspace.Open(w.home).ChangeMCP(change)
}
func (w *fakeWS) ListProjects() ([]workspace.Project, error) {
	if w.home == "" {
		return nil, nil
	}
	return workspace.Open(w.home).ListProjects()
}

func (w *fakeWS) LoadRoles() ([]workspace.Role, []workspace.RoleProblem, error) {
	return w.roles, w.problems, nil
}
func (w *fakeWS) DeleteRole(file string) error {
	for i, r := range w.roles {
		if r.File == file {
			w.roles = append(w.roles[:i], w.roles[i+1:]...)
			return nil
		}
	}
	return errors.New("no such file")
}
func (w *fakeWS) RolesDir() string            { return w.dir }
func (w *fakeWS) RolePath(file string) string { return filepath.Join(w.dir, file) }
func (w *fakeWS) CreateRole(file, name string, kind workspace.RoleKind) error {
	// The real one is tested in internal/workspace; this writes the same file.
	f, err := os.OpenFile(w.RolePath(file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return workspace.ErrRoleExists
	}
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(workspace.RoleTemplate(name, kind))
	return err
}
func (w *fakeWS) CreateRoleVariant(srcFile, file, name string) error {
	return errors.New("the fake does not make variants")
}
func (w *fakeWS) RenameRole(file, newFile, newName string) error {
	return errors.New("the fake does not rename roles")
}
func (w *fakeWS) LoadNotify() (workspace.NotifyConfig, error) { return w.notify, nil }
func (w *fakeWS) LoadHooks() workspace.HookConfig             { return w.hooks }
func (w *fakeWS) SaveNotify(c workspace.NotifyConfig) error   { w.notify = c; return nil }
func (w *fakeWS) UpdateNotify(change func(*workspace.NotifyConfig)) (workspace.NotifyConfig, error) {
	change(&w.notify)
	return w.notify, nil
}
func (w *fakeWS) SetMuted(name string, muted bool) (workspace.NotifyConfig, error) {
	var out []string
	for _, n := range w.notify.Muted {
		if n != name {
			out = append(out, n)
		}
	}
	w.notify.Muted = out
	return w.notify, nil
}

// fakeHost is the shell as the Settings page sees it.
type fakeHost struct {
	ws           *fakeWS // the Arbor home's files; every test gives one
	notice       string
	notices      []string
	views        []common.ViewKind
	reloaded     int
	hookLast     map[string]string
	resets       int
	agentFolders []claudeagents.Folder
}

func (h *fakeHost) Workspace() Workspace             { return h.ws }
func (h *fakeHost) UserHome() string                 { return "/home/test" }
func (h *fakeHost) Notice(t string)                  { h.notice = t }
func (h *fakeHost) AddNotice(t string)               { h.notices = append(h.notices, t) }
func (h *fakeHost) Layout() (int, int)               { return 60, 20 }
func (h *fakeHost) ShowView(v common.ViewKind)       { h.views = append(h.views, v) }
func (h *fakeHost) ResetMotion()                     { h.resets++ }
func (h *fakeHost) ReloadNotifyConfig()              { h.reloaded++ }
func (h *fakeHost) HookLastWords() map[string]string { return h.hookLast }

func press(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// newState builds a State on a temp settings file. Claude is pretended
// missing so the start is the same everywhere.
func newState(t *testing.T, h *fakeHost, mod func(*keys.Settings)) *State {
	t.Helper()
	setClaude(t, false)
	set := keys.DefaultSettings()
	if mod != nil {
		mod(&set)
	}
	return New(h, set, filepath.Join(t.TempDir(), "settings.json"))
}

// setClaude pretends the claude program is (or is not) on PATH for one test.
func setClaude(t *testing.T, ok bool) {
	t.Helper()
	old := common.ClaudeAvailable
	common.ClaudeAvailable = func() bool { return ok }
	t.Cleanup(func() { common.ClaudeAvailable = old })
}

func TestTabsSwitchAndWrapAndKeepTheirCursors(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	if s.Tab() != TabGeneral {
		t.Fatalf("starts on %v", s.Tab())
	}
	s.HandleKey(h, press("j"))
	s.HandleKey(h, press("j"))
	if *s.Cursor() != 2 {
		t.Fatalf("cursor = %d after two j", *s.Cursor())
	}
	s.HandleKey(h, press("]"))
	if s.Tab() != TabBackends {
		t.Errorf("] went to %v", s.Tab())
	}
	s.HandleKey(h, press("["))
	if s.Tab() != TabGeneral || *s.Cursor() != 2 {
		t.Errorf("back on General the cursor was %d, want 2", *s.Cursor())
	}
	s.Enter(h)
	s.HandleKey(h, press("["))
	if s.Tab() != TabMCP {
		t.Errorf("[ on the first tab should wrap to the last, got %v", s.Tab())
	}
	s.HandleKey(h, press("tab"))
	if s.Tab() != TabGeneral {
		t.Errorf("tab on the last tab should wrap to the first, got %v", s.Tab())
	}
}

func TestEscGoesHomeAndUnknownKeysAreNotTaken(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	s.HandleKey(h, press("esc"))
	if len(h.views) != 1 || h.views[0] != common.ViewAgents {
		t.Errorf("esc showed %v", h.views)
	}
	if _, used := s.HandleKey(h, press("q")); used {
		t.Error("q belongs to the shell, the page must not take it")
	}
}

func TestGeneralRowsEachChangeAndSave(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	// Vim toggles and clears a half-typed motion.
	s.changeSetting(h, RowVim, false)
	if s.Settings.Vim || h.resets != 1 {
		t.Errorf("vim = %v, resets = %d", s.Settings.Vim, h.resets)
	}
	// Summaries flips between shown and hidden and saves each time.
	s.changeSetting(h, RowSummaries, false)
	if !s.Settings.HideSummaries || s.SettingValue(RowSummaries) != "hidden" {
		t.Errorf("summaries = hidden %v, value %q", s.Settings.HideSummaries, s.SettingValue(RowSummaries))
	}
	s.changeSetting(h, RowSummaries, false)
	if s.Settings.HideSummaries {
		t.Error("summaries did not come back to shown")
	}
	// Poll cycles through its choices and wraps.
	start := s.Settings.PollSeconds
	var seen []int
	for range pollChoices {
		s.changeSetting(h, RowPoll, false)
		seen = append(seen, s.Settings.PollSeconds)
	}
	if seen[len(seen)-1] != pollChoices[(indexOf(pollChoices, start)+len(pollChoices))%len(pollChoices)] {
		t.Errorf("poll did not come back round: %v from %d", seen, start)
	}
	// Quiet moves to the next larger choice.
	s.Settings.QuietMinutes = 15
	s.changeSetting(h, RowQuiet, false)
	if s.Settings.QuietMinutes != 20 {
		t.Errorf("quiet = %d, want 20", s.Settings.QuietMinutes)
	}
	// The context thresholds start at their defaults and cycle through the steps.
	if s.Settings.ContextWrapAt() != 150_000 || s.Settings.ContextCloseAt() != 250_000 {
		t.Errorf("context defaults = %d, %d", s.Settings.ContextWrapAt(), s.Settings.ContextCloseAt())
	}
	s.changeSetting(h, RowContextWrap, false)
	s.changeSetting(h, RowContextClose, false)
	if s.Settings.ContextWrap != 200_000 || s.Settings.ContextClose != 300_000 {
		t.Errorf("context after one step = %d, %d", s.Settings.ContextWrap, s.Settings.ContextClose)
	}
	if nextChoice(contextChoices, 400_000) != contextChoices[0] {
		t.Error("the context choices should wrap round after the largest")
	}
	// Effort belongs to the selected subscription.
	s.changeSetting(h, RowEffort, false)
	if s.Settings.Effort(keys.ClaudeCode) != "low" {
		t.Errorf("effort = %q, want low", s.Settings.Effort(keys.ClaudeCode))
	}
	s.Settings.Provider = keys.Codex
	s.changeSetting(h, RowEffort, false)
	if s.Settings.Effort(keys.Codex) != "low" || s.Settings.Effort(keys.ClaudeCode) != "low" {
		t.Errorf("efforts = %v", s.Settings.Efforts)
	}
	s.Settings.Provider = keys.ClaudeCode
	// Space on a text row only points at enter.
	s.changeSetting(h, RowEditor, false)
	if h.notice != "Press enter to edit this one" || s.Editing() {
		t.Errorf("notice = %q editing = %v", h.notice, s.Editing())
	}
	// Everything above was saved to the file.
	back, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || back.QuietMinutes != 20 || back.ContextWrap != 200_000 {
		t.Errorf("file: %+v, %v", back, err)
	}
}

func indexOf(list []int, v int) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return -1
}

func TestTypedSettingsAreCheckedBeforeSaving(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	// A model name with a space is refused and the box stays open.
	s.MoveTab(h, 1) // the Backends tab has the Model row
	rows := s.page.rows()
	for i, r := range rows {
		if r == RowModel {
			*s.Cursor() = i
		}
	}
	s.beginSettingEdit(h, RowModel)
	s.EditInput().SetValue("bad name")
	s.HandleKey(h, press("enter"))
	if !s.Editing() || h.notice != BadModelNotice {
		t.Errorf("editing = %v, notice = %q", s.Editing(), h.notice)
	}
	s.EditInput().SetValue("claude-x.1")
	s.HandleKey(h, press("enter"))
	if s.Editing() || s.Settings.Model(keys.ClaudeCode) != "claude-x.1" {
		t.Errorf("editing = %v, model = %q", s.Editing(), s.Settings.Model(keys.ClaudeCode))
	}
	// A lead prompt that is not a file is refused.
	if s.saveLeadPrompt(h, filepath.Join(t.TempDir(), "nope.md")) {
		t.Error("a missing lead prompt file was accepted")
	}
	if !s.saveLeadPrompt(h, "") || s.Settings.LeadPromptFile != keys.DefaultLeadPromptFile {
		t.Error("empty should go back to the default")
	}
}

func TestSaveFailureLeavesTheSettingsAlone(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	// A path whose parent is a file cannot be written.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.SettingsPath = filepath.Join(blocker, "s.json")
	before := s.Settings.Vim
	if s.SaveSetting(h, "Vim mode", func(st *keys.Settings) { st.Vim = !st.Vim }) {
		t.Fatal("saving under a file should fail")
	}
	if s.Settings.Vim != before || !strings.HasPrefix(h.notice, "Could not save Vim mode") {
		t.Errorf("vim = %v, notice = %q", s.Settings.Vim, h.notice)
	}
}

// With claude missing at the start, nothing opens by itself: the status bar
// says it in one plain line.
func TestClaudeMissingAtStartOpensNothingAndSaysSo(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{dir: t.TempDir()}}
	s := newState(t, h, nil)
	if s.Settings.Provider != keys.ClaudeCode || len(h.notices) != 0 {
		t.Errorf("provider %s, notices %v", s.Settings.Provider, h.notices)
	}
	if got := s.ReadyNotice(); got != "Claude Code is not ready (claude not found on PATH)" {
		t.Errorf("ready notice = %q", got)
	}
	setClaude(t, true)
	s.RefreshReady()
	if got := s.ReadyNotice(); got != "" {
		t.Errorf("claude is there, but the notice says %q", got)
	}
}

func TestProviderSwitchGoesToTheOtherSubscriptionWhenReady(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{dir: t.TempDir()}}
	s := newState(t, h, nil)
	setClaude(t, true)
	// Codex has not answered yet: s refuses and asks for the check.
	s.ToggleProvider(h)
	if !strings.Contains(h.notice, "Codex is not ready") || !strings.Contains(h.notice, "can't switch") || !s.CodexWanted {
		t.Errorf("notice = %q, codexWanted = %v", h.notice, s.CodexWanted)
	}
	// Codex answers "ready": s now moves there and saves.
	s.HandleCodexStatus(CodexStatusMsg{Why: ""})
	s.ToggleProvider(h)
	if s.Settings.Provider != keys.Codex || h.notice != "Now using Codex (your ChatGPT subscription)" {
		t.Errorf("provider=%s notice=%q", s.Settings.Provider, h.notice)
	}
	if back, _ := keys.LoadSettings(s.SettingsPath); back.Provider != keys.Codex {
		t.Errorf("saved provider = %s", back.Provider)
	}
	// And back to Claude Code.
	s.ToggleProvider(h)
	if s.Settings.Provider != keys.ClaudeCode {
		t.Errorf("provider = %s, want back on Claude Code", s.Settings.Provider)
	}
	// With claude gone, s from Codex refuses to go back.
	s.Settings.Provider = keys.Codex
	setClaude(t, false)
	s.ToggleProvider(h)
	if s.Settings.Provider != keys.Codex || !strings.Contains(h.notice, "claude not found on PATH") {
		t.Errorf("provider=%s notice=%q", s.Settings.Provider, h.notice)
	}
}

func TestCodexCheckIsAskedOnceAndItsAnswerIsShown(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{dir: t.TempDir()}}
	s := newState(t, h, nil)
	if s.CodexCheckCmd() != nil {
		t.Error("no check was asked for")
	}
	s.CodexWanted = true
	if s.CodexCheckCmd() == nil || s.CodexWanted {
		t.Error("the check should start once and clear the request")
	}
	s.Settings.Provider = keys.Codex
	s.HandleCodexStatus(CodexStatusMsg{Why: "not logged in"})
	if s.NotReadyFor(keys.Codex) != "not logged in" || s.ReadyNotice() != "Codex is not ready (not logged in)" {
		t.Errorf("why = %q, notice = %q", s.NotReadyFor(keys.Codex), s.ReadyNotice())
	}
}

func TestCodexChosenAtStartAsksForTheCheck(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{dir: t.TempDir()}}
	s := newState(t, h, func(st *keys.Settings) { st.Provider = keys.Codex })
	if s.Settings.Provider != keys.Codex || !s.CodexWanted {
		t.Errorf("provider %s, codexWanted %v", s.Settings.Provider, s.CodexWanted)
	}
	if got := s.ReadyNotice(); got != "Codex is not ready (checking…)" {
		t.Errorf("ready notice = %q", got)
	}
}

func TestRolesTabListsGoodAndBadFilesAndDeletes(t *testing.T) {
	ws := &fakeWS{
		roles:    []workspace.Role{{File: "a.md", Name: "a", Backend: keys.ClaudeCode}, {File: "b.md", Name: "b", Backend: keys.ClaudeCode}},
		problems: []workspace.RoleProblem{{File: "bad.md", Reason: "no backend"}},
		dir:      t.TempDir(),
	}
	h := &fakeHost{ws: ws}
	s := newState(t, h, nil)
	s.Enter(h) // reads the roles, as arriving on the page does
	s.ShowIdentities(h)
	if s.Tab() != TabRoles || len(s.Roles()) != 2 {
		t.Fatalf("tab = %v, roles = %d", s.Tab(), len(s.Roles()))
	}
	// Rows: two good, one bad.
	rows := s.RoleRows()
	if len(rows) != 3 || !rows[2].Bad {
		t.Fatalf("rows = %+v", rows)
	}
	// Delete the first role: d asks, y does it.
	s.HandleKey(h, press("d"))
	if s.RoleMode() != RoleDelete || !s.CapturesKeys() {
		t.Fatalf("mode = %v", s.RoleMode())
	}
	s.HandleKey(h, press("y"))
	if len(s.Roles()) != 1 || s.RoleMode() != RoleList {
		t.Errorf("roles = %d, mode = %v", len(s.Roles()), s.RoleMode())
	}
	// Any key but y cancels.
	s.HandleKey(h, press("d"))
	s.HandleKey(h, press("n"))
	if len(s.Roles()) != 1 || s.RoleMode() != RoleList {
		t.Error("n should cancel the delete")
	}
	// A bad file has no role to delete.
	*s.Cursor() = 1
	if got := s.SelectedRole(); got.Problem == nil {
		t.Errorf("selected = %+v, want the bad file", got)
	}
}

func TestCheckRolesNamesBadFilesAndNewRoleNameIsChecked(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{problems: []workspace.RoleProblem{{File: "x.md", Reason: "r"}}, dir: t.TempDir()}}
	s := newState(t, h, nil)
	CheckRoles(h)
	if len(h.notices) != 1 || !strings.Contains(h.notices[0], "1 identity file(s) can't be used") {
		t.Errorf("notices = %v", h.notices)
	}
	// A name with no letters or digits is refused and nothing is created.
	s.createRole(h, "!!!")
	if s.RoleMessage() == "" {
		t.Error("a name with no letters should say why it was refused")
	}
}

func TestNotificationsTabTogglesAndUnmutes(t *testing.T) {
	ws := &fakeWS{notify: workspace.DefaultNotifyConfig()}
	ws.notify.Muted = []string{"agent-1"}
	h := &fakeHost{ws: ws}
	s := newState(t, h, nil)
	s.Enter(h)
	s.HandleKey(h, press("["))
	s.HandleKey(h, press("["))
	s.HandleKey(h, press("["))
	if s.Tab() != TabNotify {
		t.Fatalf("tab = %v", s.Tab())
	}
	was := ws.notify.Enabled
	s.HandleKey(h, press("enter"))
	if ws.notify.Enabled == was || h.reloaded != 1 {
		t.Errorf("enabled = %v, reloaded = %d", ws.notify.Enabled, h.reloaded)
	}
	// d on a fixed row only explains.
	s.HandleKey(h, press("d"))
	if h.notice != "Select a muted agent to unmute it" {
		t.Errorf("notice = %q", h.notice)
	}
	// d on the muted agent unmutes it through the workspace.
	*s.Cursor() = notifyFixedRows
	s.HandleKey(h, press("d"))
	if len(ws.notify.Muted) != 0 || h.reloaded != 2 || !strings.HasPrefix(h.notice, "Unmuted") {
		t.Errorf("muted = %v, reloaded = %d, notice = %q", ws.notify.Muted, h.reloaded, h.notice)
	}
}

// The hooks are shown on the Notifications tab, read only: the file's path,
// each event's program (not its arguments) with its last result, and each
// problem, an unknown event word included.
func TestNotificationsTabShowsTheHooksReadOnly(t *testing.T) {
	ws := &fakeWS{notify: workspace.DefaultNotifyConfig()}
	ws.notify.Muted = []string{"agent-1"}
	ws.hooks = workspace.HookConfig{Path: "/h/hooks.json", Exists: true,
		Hooks:    map[string][]string{"needs_you": {"/bin/ping-me", "--secret-arg"}},
		Problems: []string{`hooks.json names an event Arbor does not know: "quiet"`}}
	h := &fakeHost{ws: ws, hookLast: map[string]string{"needs_you": "failed at 14:03: exit status 1"}}
	s := newState(t, h, nil)
	s.Enter(h)
	s.HandleKey(h, press("["))
	s.HandleKey(h, press("["))
	s.HandleKey(h, press("["))
	if s.Tab() != TabNotify {
		t.Fatalf("tab = %v", s.Tab())
	}
	var texts []string
	for _, r := range s.notifyRows() {
		texts = append(texts, r.Text)
	}
	all := strings.Join(texts, "\n")
	for _, want := range []string{"Hooks file: /h/hooks.json", "Hook needs_you: /bin/ping-me (failed at 14:03: exit status 1)", `Hook problem: hooks.json names an event Arbor does not know: "quiet"`} {
		if !strings.Contains(all, want) {
			t.Errorf("rows lack %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "--secret-arg") {
		t.Error("a hook's arguments are shown")
	}
	if s.notifyCount() != notifyFixedRows+1+3 {
		t.Errorf("count = %d", s.notifyCount())
	}
	// Every hooks row is read only: no key changes anything.
	for i := notifyFixedRows + 1; i < s.notifyCount(); i++ {
		*s.Cursor() = i
		for _, k := range []string{"enter", " ", "d"} {
			s.HandleKey(h, press(k))
			if !strings.Contains(h.notice, "Arbor only reads it") || len(ws.notify.Muted) != 1 || h.reloaded != 0 {
				t.Errorf("row %d key %q: notice %q, muted %v", i, k, h.notice, ws.notify.Muted)
			}
		}
		if d := s.notifyDetail(); d.Keys != "read only: edit hooks.json by hand" {
			t.Errorf("row %d detail = %+v", i, d)
		}
	}
	// No hooks.json: one row saying so.
	ws.hooks = workspace.HookConfig{Path: "/h/hooks.json"}
	s.reloadNotifyTab(h)
	rows := s.notifyRows()
	if last := rows[len(rows)-1].Text; last != "Hooks: none (no hooks.json)" {
		t.Errorf("last row = %q", last)
	}
}

func TestUpdateOnlyTakesItsOwnMessages(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{dir: t.TempDir()}}
	s := newState(t, h, nil)
	if _, used := s.Update(h, tea.WindowSizeMsg{}); used {
		t.Error("a window size is not Settings'")
	}
	if _, used := s.Update(h, CodexStatusMsg{Why: ""}); !used || !s.CodexKnown {
		t.Error("the Codex answer should be taken and remembered")
	}
}

// SetRoleField is not used by the fake workspace's tests; the Identities tests
// use the real workspace (see identities_test.go).
func (w *fakeWS) SetRoleField(file, key, value string) (string, error) {
	return "", errors.New("not in the fake")
}

// ClaudeAgentFolders: the fake host has none unless a test sets them.
func (h *fakeHost) ClaudeAgentFolders() []claudeagents.Folder { return h.agentFolders }
