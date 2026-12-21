package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// These tests cover the Settings page's tabs: switching, the program status
// lines (with a fake codex program), the Alerts tab, and the 80x24
// layout of every tab. Roles have their own file (roles_test.go).

// goTab switches to a tab of the strip with the ] key. TabRoles is not in the
// strip: it is the Identities page, which opens as its own page.
func goTab(t *testing.T, m *Model, tab settingsview.Tab) {
	t.Helper()
	if tab == settingsview.TabRoles {
		m.openOverlay(ovIdentities)
		m.View()
		if m.keys.Tab() != tab || m.one.overlay != ovIdentities {
			t.Fatalf("could not open the Identities page (overlay %q)", m.one.overlay.name())
		}
		return
	}
	if m.keys.Tab() == settingsview.TabRoles { // leaving the page: back to Settings
		m.openOverlay(ovSettings)
		m.View()
	}
	for i := 0; i < int(settingsview.TabCount) && m.keys.Tab() != tab; i++ {
		_, cmd := m.Update(keyMsg("]"))
		feed(m, cmd)
	}
	if m.keys.Tab() != tab {
		t.Fatalf("could not reach tab %d", tab)
	}
}

// pageText is the whole screen without colors.
func pageText(m *Model) string { return ansi.Strip(m.View()) }

// ---- switching ----

func TestBracketsTabAndShiftTabSwitchTheTabsAndWrap(t *testing.T) {
	e := settingsEnv(t)
	m := e.m
	if m.keys.Tab() != settingsview.TabAgents {
		t.Fatalf("the page opens on tab %d, want Agents", m.keys.Tab())
	}
	steps := []struct {
		key  string
		want settingsview.Tab
	}{
		{"]", settingsview.TabTheme}, {"tab", settingsview.TabAlerts}, {"]", settingsview.TabAutopilot}, {"]", settingsview.TabMCP}, {"]", settingsview.TabAdvanced}, {"]", settingsview.TabAgents},
		{"[", settingsview.TabAdvanced}, {"[", settingsview.TabMCP}, {"[", settingsview.TabAutopilot}, {"shift+tab", settingsview.TabAlerts},
	}
	for _, s := range steps {
		if s.key == "shift+tab" {
			send(m, tea.KeyMsg{Type: tea.KeyShiftTab})
		} else {
			press(m, s.key)
		}
		if m.keys.Tab() != s.want {
			t.Fatalf("after %s: tab %d, want %d", s.key, m.keys.Tab(), s.want)
		}
	}
}

func TestHAndLSwitchTabsWithVimOn(t *testing.T) {
	e := settingsEnv(t) // vim is on by default
	press(e.m, "l")
	press(e.m, "l")
	if e.m.keys.Tab() != settingsview.TabAlerts {
		t.Errorf("l twice: tab %d, want Alerts", e.m.keys.Tab())
	}
	press(e.m, "h")
	if e.m.keys.Tab() != settingsview.TabTheme || e.m.view != common.ViewSettings {
		t.Errorf("h: tab %d view %v, want Theme on the Settings page", e.m.keys.Tab(), e.m.view)
	}
}

func TestWithVimOffHStillGoesHomeAndBracketsSwitch(t *testing.T) {
	e := newHomeEnv(t, true, vimOffSettings())
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	goView(e.m, common.ViewAgents)
	openSettings(e.m)
	press(e.m, "]")
	if e.m.keys.Tab() != settingsview.TabTheme {
		t.Fatalf("] with vim off: tab %d", e.m.keys.Tab())
	}
	goView(e.m, common.ViewAgents)
	if e.m.view != common.ViewAgents {
		t.Errorf("1 with vim off: view %v, want Home", e.m.view)
	}
}

func TestEachTabKeepsItsCursorAndReopeningStartsOnAgents(t *testing.T) {
	e := settingsEnv(t)
	press(e.m, "j")
	press(e.m, "j") // Agents: third row
	press(e.m, "]")
	press(e.m, "j") // Theme: second row
	press(e.m, "[")
	if got := *e.m.keys.Cursor(); got != 2 {
		t.Errorf("Agents cursor = %d after coming back, want 2", got)
	}
	press(e.m, "]")
	press(e.m, "esc")
	openSettings(e.m)
	if e.m.keys.Tab() != settingsview.TabAgents {
		t.Errorf("reopened on tab %d, want Agents", e.m.keys.Tab())
	}
}

// ---- Agents and Advanced ----

func TestAgentsTabHasTheAgentRowsOnly(t *testing.T) {
	e := settingsEnv(t)
	text := pageText(e.m)
	for _, want := range []string{"Agents", "Claude model:", "Rules:", "Team file:", "Lead prompt:"} {
		if !strings.Contains(text, want) {
			t.Errorf("Agents tab lacks %q:\n%s", want, text)
		}
	}
	for _, not := range []string{"Provider:", "Model:", "Effort:"} {
		if strings.Contains(text, not) {
			t.Errorf("Agents tab still has %q", not)
		}
	}
}

func TestAdvancedTabHasProviderModelEffortAndAStatusLinePerProgram(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no codex
	e := newHomeEnv(t, true, keys.DefaultSettings())
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	goView(e.m, common.ViewAgents)
	openSettings(e.m)
	goTab(t, e.m, settingsview.TabAdvanced)
	text := pageText(e.m)
	for _, want := range []string{
		"Notes run on: Claude Code", "Model: sonnet", "Effort:", "Claude Code: installed", "Codex: not installed",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Advanced tab lacks %q:\n%s", want, text)
		}
	}
	// Each of the six programs has a line: no API provider, no key.
	for _, gone := range []string{"Anthropic", "OpenAI", "Gemini", "OpenRouter", "Custom", "key saved", "key missing", ":keys"} {
		if strings.Contains(text, gone) {
			t.Errorf("Advanced tab still has %q:\n%s", gone, text)
		}
	}
}

func TestClaudeStatusSaysNotFoundWhenClaudeIsMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	e := newHomeEnv(t, false, keys.DefaultSettings())
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	goView(e.m, common.ViewAgents)
	openSettings(e.m)
	goTab(t, e.m, settingsview.TabAdvanced)
	if text := pageText(e.m); !strings.Contains(text, "Claude Code: not found") {
		t.Errorf("claude missing is not shown:\n%s", text)
	}
}

func TestModelAndEffortRowsLiveOnTheAdvancedTab(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowModel)
	press(e.m, "enter")
	if !e.m.keys.Editing() {
		t.Fatal("enter on the Model row did not open the text box")
	}
	backspaces(e.m, 10)
	typeLine(e.m, "opus")
	if got := savedSettings(t, e).Models[keys.ClaudeCode]; got != "opus" {
		t.Errorf("saved model = %q", got)
	}
	onRow(e.m, settingsview.RowEffort)
	press(e.m, "enter")
	if got := savedSettings(t, e).Efforts[keys.ClaudeCode]; got != "low" {
		t.Errorf("saved effort = %q", got)
	}
}

// fakeCodex puts a fake codex program first on PATH. It records its arguments
// and whether CODEX_API_KEY reached it, and prints what a real one prints.
func fakeCodex(t *testing.T, script string) (dir string) {
	t.Helper()
	oldStatus := common.CodexStatus
	common.CodexStatus = realCodexStatus
	t.Cleanup(func() { common.CodexStatus = oldStatus })
	dir = t.TempDir()
	bin := filepath.Join(dir, "codex")
	text := "#!/bin/sh\necho \"$@\" > \"" + dir + "/args.txt\"\n" +
		"echo \"CODEX_API_KEY=${CODEX_API_KEY-unset} OPENAI_API_KEY=${OPENAI_API_KEY-unset}\" > \"" + dir + "/env.txt\"\n" + script
	if err := os.WriteFile(bin, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CODEX_API_KEY", "sentinel-codex-key")
	t.Setenv("OPENAI_API_KEY", "sentinel-openai-key")
	return dir
}

// openBackendsWithCodex opens Settings (running the login check) and returns
// the model on the Advanced tab.
func openBackendsWithCodex(t *testing.T) *Model {
	t.Helper()
	e := newHomeEnv(t, true, keys.DefaultSettings())
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	goView(e.m, common.ViewAgents)
	cmd := openSettings(e.m)
	if e.m.keys.CodexKnown {
		t.Fatal("opening Settings did not start the codex check")
	}
	if text := e.m.codexLinesText(); !strings.Contains(text, "checking") {
		t.Errorf("codex line while checking: %q", text)
	}
	feed(e.m, cmd)
	goTab(t, e.m, settingsview.TabAdvanced)
	return e.m
}

// codexLinesText is the short codex status, for tests.
func (m *Model) codexLinesText() string { s, _ := m.keys.CodexLines(); return s }

func TestCodexLoggedInIsShownAfterOneCheckWithKeysStripped(t *testing.T) {
	dir := fakeCodex(t, "echo 'Logged in using ChatGPT'\n")
	m := openBackendsWithCodex(t)
	if text := pageText(m); !strings.Contains(text, "Codex: logged in") {
		t.Errorf("codex is not shown as logged in:\n%s", text)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args.txt"))
	if strings.TrimSpace(string(args)) != "login status" {
		t.Errorf("codex was run with %q, want login status", args)
	}
	env, _ := os.ReadFile(filepath.Join(dir, "env.txt"))
	if got := strings.TrimSpace(string(env)); got != "CODEX_API_KEY=unset OPENAI_API_KEY=unset" {
		t.Errorf("keys reached codex: %q", got)
	}
	// Switching tabs does not run it again.
	before, _ := os.Stat(filepath.Join(dir, "args.txt"))
	press(m, "[")
	press(m, "]")
	after, _ := os.Stat(filepath.Join(dir, "args.txt"))
	if !before.ModTime().Equal(after.ModTime()) {
		t.Error("the codex check ran again without leaving Settings")
	}
}

func TestCodexNotLoggedInShowsTheReason(t *testing.T) {
	fakeCodex(t, "echo 'Not logged in' >&2\nexit 1\n")
	m := openBackendsWithCodex(t)
	if text := pageText(m); !strings.Contains(text, "Codex: not logged in") {
		t.Errorf("codex not shown as logged out:\n%s", text)
	}
	if long := m.keys.SettingValue(settingsview.BackendRow("codex")); !strings.Contains(long, "not logged in") {
		t.Errorf("long form lacks the codex message: %q", long)
	}
}

func TestCodexLoginCheckTimesOut(t *testing.T) {
	old := common.CodexCheckTimeout
	common.CodexCheckTimeout = 150 * time.Millisecond
	t.Cleanup(func() { common.CodexCheckTimeout = old })
	fakeCodex(t, "exec sleep 5\n")
	start := time.Now()
	m := openBackendsWithCodex(t)
	if time.Since(start) > 3*time.Second {
		t.Error("the check did not give up")
	}
	if s, _ := m.keys.CodexLines(); s != "not logged in" || !strings.Contains(m.keys.SettingValue(settingsview.BackendRow("codex")), "timed out") {
		t.Errorf("timeout shown as %q / %q", s, m.keys.SettingValue(settingsview.BackendRow("codex")))
	}
}

func TestNoCodexMeansNoCheck(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	e := newHomeEnv(t, true, keys.DefaultSettings())
	goView(e.m, common.ViewAgents)
	cmd := openSettings(e.m)
	for _, msg := range messages(cmd) {
		if _, ok := msg.(settingsview.CodexStatusMsg); ok {
			t.Error("a codex check ran with no codex installed")
		}
	}
}

// ---- Alerts ----

func TestNotificationsTabTogglesEnabledAndWritesNotifyJSON(t *testing.T) {
	e := settingsEnv(t)
	goTab(t, e.m, settingsview.TabAlerts)
	if text := pageText(e.m); !strings.Contains(text, "Notifications: on") {
		t.Fatalf("default is not on:\n%s", text)
	}
	press(e.m, "enter")
	cfg, err := e.ws.LoadNotify()
	if err != nil || cfg.Enabled {
		t.Errorf("after enter: %+v, %v", cfg, err)
	}
	if text := pageText(e.m); !strings.Contains(text, "Notifications: off") {
		t.Errorf("tab did not follow:\n%s", text)
	}
	press(e.m, " ")
	if cfg, _ := e.ws.LoadNotify(); !cfg.Enabled {
		t.Error("space did not turn it back on")
	}
}

func TestNotificationsTabListsMutesAndDUnmutes(t *testing.T) {
	e := settingsEnv(t)
	for _, name := range []string{"noisy", "chatty"} {
		if _, err := e.ws.SetMuted(name, true); err != nil {
			t.Fatal(err)
		}
	}
	press(e.m, "esc")
	openSettings(e.m) // reopen so the tab reads the file
	goTab(t, e.m, settingsview.TabAlerts)
	text := pageText(e.m)
	if !strings.Contains(text, "Muted: chatty") || !strings.Contains(text, "Muted: noisy") {
		t.Fatalf("mutes not listed:\n%s", text)
	}
	press(e.m, "j") // past the Notifications, Quiet after and Quiet notices rows
	press(e.m, "j")
	press(e.m, "j") // chatty (sorted first)
	press(e.m, "d")
	cfg, _ := e.ws.LoadNotify()
	if cfg.IsMuted("chatty") || !cfg.IsMuted("noisy") {
		t.Errorf("d unmuted the wrong one: %+v", cfg)
	}
	if text := pageText(e.m); strings.Contains(text, "Muted: chatty") || !strings.Contains(text, "Muted: noisy") {
		t.Errorf("list did not follow:\n%s", text)
	}
}

func TestDOnTheEnabledRowDoesNotUnmuteAnything(t *testing.T) {
	e := settingsEnv(t)
	if _, err := e.ws.SetMuted("keep", true); err != nil {
		t.Fatal(err)
	}
	press(e.m, "esc")
	openSettings(e.m)
	goTab(t, e.m, settingsview.TabAlerts)
	press(e.m, "d")
	if cfg, _ := e.ws.LoadNotify(); !cfg.IsMuted("keep") {
		t.Error("d on the Enabled row unmuted an agent")
	}
}

// ---- layout ----

func TestEveryTabFitsAt80x24And120x40(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	e := settingsEnv(t)
	writeRoleFile(t, e, "bad.md", "---\nkind: agent\n---\n")
	writeRoleFile(t, e, "api.md", "---\nname: Api agent\nkind: agent\nbackend: anthropic\n---\nSome prompt line one.\nline two\nline three\nline four\nline five\n")
	if _, err := e.ws.SetMuted("someone", true); err != nil {
		t.Fatal(err)
	}
	press(e.m, "esc")
	openSettings(e.m)
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		send(e.m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for tab := settingsview.TabAgents; tab < settingsview.TabCount; tab++ {
			goTab(t, e.m, tab)
			rows := e.m.keys.RowCount()
			for i := 0; i < rows; i++ {
				*e.m.keys.Cursor() = i
				view := e.m.View()
				assertFits(t, view, size[0], size[1])
				plain := ansi.Strip(view)
				if !strings.Contains(plain, []string{"Agents", "Theme", "Alerts", "Autopilot", "MCP", "Advanced"}[tab]) {
					t.Errorf("%dx%d tab %d row %d: tab name missing:\n%s", size[0], size[1], tab, i, plain)
				}
				// Identities has its own page: the strip never names it.
				if strings.Contains(plain, "Identities") {
					t.Errorf("%dx%d tab %d row %d: the strip still has Identities:\n%s", size[0], size[1], tab, i, plain)
				}
			}
		}
		if bar := barOf(e.m); ansi.StringWidth(bar) != size[0] {
			t.Errorf("%dx%d bar = %q", size[0], size[1], bar)
		}
	}
}
