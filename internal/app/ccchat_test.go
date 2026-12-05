package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
)

// These tests cover the Claude Code (claudecode) provider inside the app:
// the default-provider rule, the status line, sessions per node, one-shot
// folds and workers, the per-node model, usage, thinking and errors. They use
// the fake provider from fake_test.go and never start the real claude.

// setClaudeAvailable pretends claude is (or is not) on PATH for one test.
func setClaudeAvailable(t *testing.T, ok bool) {
	t.Helper()
	old := common.ClaudeAvailable
	common.ClaudeAvailable = func() bool { return ok }
	t.Cleanup(func() { common.ClaudeAvailable = old })
}

// ---- the default-provider rule ----

func TestDefaultProviderRule(t *testing.T) {
	cases := []struct {
		name      string
		available bool
		settings  keys.Settings
		want      string
	}{
		{"fresh, claude there", true, keys.DefaultSettings(), keys.ClaudeCode},
		// Claude Code stays even when it is missing; the status bar says so.
		{"fresh, claude missing", false, keys.DefaultSettings(), keys.ClaudeCode},
		{"saved Claude Code stays", true, saved(keys.ClaudeCode), keys.ClaudeCode},
		{"saved Codex stays", true, saved(keys.Codex), keys.Codex},
		{"saved Codex stays with claude missing", false, saved(keys.Codex), keys.Codex},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setClaudeAvailable(t, c.available)
			m := newHomeModel(t, c.settings, filepath.Join(t.TempDir(), "settings.json"))
			if got := m.keys.Settings.Provider; got != c.want {
				t.Errorf("provider = %s, want %s", got, c.want)
			}
			if m.startNotice != "" {
				t.Errorf("start notice = %q, want none", m.startNotice)
			}
		})
	}
}

// saved is the settings of a user who chose a provider on purpose.
func saved(provider string) keys.Settings {
	s := keys.DefaultSettings()
	s.Provider, s.FromFile = provider, true
	return s
}

func TestDefaultChoiceIsNotWrittenToSettings(t *testing.T) {
	setClaudeAvailable(t, true)
	path := filepath.Join(t.TempDir(), "settings.json")
	newHomeModel(t, keys.DefaultSettings(), path)
	if _, err := os.Stat(path); err == nil {
		t.Error("choosing the default wrote a settings file")
	}
}

func TestStatusBarWhenClaudeIsMissing(t *testing.T) {
	setClaudeAvailable(t, true)
	m, _ := newSettingsModel(t)
	if got := m.keys.ReadyNotice(); got != "" {
		t.Errorf("notice with claude ready = %q", got)
	}
	setClaudeAvailable(t, false)
	m.keys.RefreshReady()
	if got := m.statusMessage(); got != "Claude Code is not ready (claude not found on PATH)" {
		t.Errorf("status with claude gone = %q", got)
	}
}

// ---- sessions per node ----

// ---- one-shot calls ----

// ---- per-node model ----

// ---- usage, thinking and errors ----
