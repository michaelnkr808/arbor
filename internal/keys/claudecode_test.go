package keys

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheTwoSubscriptionsAndTheirDefaults(t *testing.T) {
	var ids []string
	for _, p := range Providers() {
		ids = append(ids, p.ID)
	}
	if strings.Join(ids, " ") != "claudecode codex" {
		t.Errorf("providers = %v, want only the two subscriptions", ids)
	}
	if DefaultModel(ClaudeCode) != "sonnet" {
		t.Errorf("default model = %q", DefaultModel(ClaudeCode))
	}
	if DisplayName(ClaudeCode) != "Claude Code (your subscription)" {
		t.Errorf("display name = %q", DisplayName(ClaudeCode))
	}
	if DefaultSettings().Effort(ClaudeCode) != "" {
		t.Error("effort should default to empty")
	}
	if DefaultSettings().Provider != ClaudeCode {
		t.Errorf("a first run starts on %q, want Claude Code", DefaultSettings().Provider)
	}
}

func TestSettingsRoundTripAndDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "settings.json")
	s, err := LoadSettings(path)
	if err != nil || s.Provider != ClaudeCode || s.FromFile {
		t.Fatalf("missing file should give defaults: %+v, %v", s, err)
	}
	s.Provider = Codex
	s.Models[Codex] = "some-model"
	s.Efforts[Codex] = "high"
	if err := SaveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	back, err := LoadSettings(path)
	if err != nil || back.Provider != Codex || back.Model(Codex) != "some-model" || back.Effort(Codex) != "high" {
		t.Fatalf("round trip = %+v, %v", back, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("temp file left behind: %v", entries)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(strings.ToLower(string(data)), "key") {
		t.Errorf("settings file mentions a key: %s", data)
	}
}

// A settings file that names a provider Arbor does not have loads without
// error, on Claude Code, and its model and effort entries are dropped.
func TestAnUnknownProviderLoadsAsClaudeCode(t *testing.T) {
	s, err := LoadSettings(writeFile(t, `{"provider":"nonsense","models":{"nonsense":"m","claudecode":"opus"},"efforts":{"nonsense":"high"},"vim":false}`))
	if err != nil || s.Provider != ClaudeCode || s.Model(ClaudeCode) != "opus" || s.Vim {
		t.Fatalf("got %+v, %v", s, err)
	}
	if len(s.Models) != 1 || len(s.Efforts) != 0 {
		t.Errorf("entries of the unknown provider were kept: %v %v", s.Models, s.Efforts)
	}
}

// A file that holds only an old provider's model entry, with Claude Code
// chosen, loads quietly.
func TestAnOldModelEntryAloneLoadsQuietly(t *testing.T) {
	s, err := LoadSettings(writeFile(t, `{"provider":"claudecode","models":{"anthropic":"claude-sonnet-5-5","gemini":"g"}}`))
	if err != nil || s.Provider != ClaudeCode || len(s.Models) != 0 {
		t.Fatalf("got %+v, %v", s, err)
	}
}
