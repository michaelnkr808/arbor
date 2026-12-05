package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm/codexp"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// These tests cover the Codex provider (codex) inside the app: that it is
// treated like Claude Code where that means "a subscription program that
// keeps the conversation" (stored sessions, one-shot folds), and
// like neither where it differs (no Arbor tools, no usage window, its own
// session ids). They use the fake provider and never start the real codex.

// setCodexStatus pretends codex is ready ("") or not ready for one test.
func setCodexStatus(t *testing.T, why string) {
	t.Helper()
	old := common.CodexStatus
	common.CodexStatus = func() string { return why }
	t.Cleanup(func() { common.CodexStatus = old })
}

func TestCodexIsRegisteredWithNoKey(t *testing.T) {
	if _, ok := agentops.Builders[keys.Codex]; !ok {
		t.Error("codex should be built")
	}
	if got := keys.DisplayName(keys.Codex); got != "Codex (your ChatGPT subscription)" {
		t.Errorf("display name = %q", got)
	}
	if keys.DefaultModel(keys.Codex) != codexp.DefaultModel {
		t.Errorf("keys default %q != codexp default %q", keys.DefaultModel(keys.Codex), codexp.DefaultModel)
	}
}

// countCodexStatus replaces the Codex check with one that counts its calls.
func countCodexStatus(t *testing.T, why string) *int {
	t.Helper()
	calls := 0
	old := common.CodexStatus
	common.CodexStatus = func() string { calls++; return why }
	t.Cleanup(func() { common.CodexStatus = old })
	return &calls
}

// settleCodex runs the Codex check and feeds the answer back, as Bubbletea
// would with the Cmd that Update or Init returned. (Tests that press keys
// throw those Cmds away, so this asks for the check itself.)
func settleCodex(m *Model) bool {
	m.keys.CodexWanted = true
	m.Update(m.codexCheckCmd()())
	return true
}

func TestStartupWithoutCodexSpawnsNoCodexProcess(t *testing.T) {
	calls := countCodexStatus(t, "")
	setClaudeAvailable(t, true)
	m, _ := newSettingsModel(t)
	if m.codexCheckCmd() != nil {
		t.Error("a startup that does not use codex must not want a codex check")
	}
	send(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	if *calls != 0 {
		t.Errorf("codex was checked %d times without being used", *calls)
	}
}

func TestCodexSelectedAtStartupChecksOnceAndStaysSelected(t *testing.T) {
	calls := countCodexStatus(t, "")
	setClaudeAvailable(t, true)
	s := keys.DefaultSettings()
	s.Provider = keys.Codex
	m := newHomeModel(t, s, t.TempDir()+"/settings.json")
	if m.keys.Settings.Provider != keys.Codex {
		t.Fatalf("provider = %s, a chosen Codex must stay while it is being checked", m.keys.Settings.Provider)
	}
	if !settleCodex(m) || *calls != 1 {
		t.Fatalf("expected one check, got %d", *calls)
	}
	if got := m.statusMessage(); got != "" {
		t.Errorf("a ready Codex should leave the status bar alone, got %q", got)
	}
}

func TestCodexNotReadyAtStartupSaysSoInTheStatusBar(t *testing.T) {
	countCodexStatus(t, "not logged in")
	s := keys.DefaultSettings()
	s.Provider = keys.Codex
	m := newHomeModel(t, s, t.TempDir()+"/settings.json")
	send(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	settleCodex(m)
	if got := m.statusMessage(); got != "Codex is not ready (not logged in)" {
		t.Errorf("the status bar should say why, got %q", got)
	}
	if m.keys.Settings.Provider != keys.Codex {
		t.Errorf("provider = %s, a chosen Codex stays", m.keys.Settings.Provider)
	}
}

func TestStatusBarWhenCodexIsNotReady(t *testing.T) {
	setCodexStatus(t, "")
	m, _ := newSettingsModel(t)
	m.keys.Settings.Provider = keys.Codex
	m.keys.HandleCodexStatus(settingsview.CodexStatusMsg{Why: ""})
	if got := m.keys.ReadyNotice(); got != "" {
		t.Errorf("notice with codex ready = %q", got)
	}
	m.keys.HandleCodexStatus(settingsview.CodexStatusMsg{Why: "not logged in"})
	if got := m.keys.ReadyNotice(); !strings.Contains(got, "Codex") || !strings.Contains(got, "not logged in") {
		t.Errorf("notice with codex not logged in = %q", got)
	}
}
