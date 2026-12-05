package keys

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeFile puts text in a new settings file and returns its path.
func writeFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOldSettingsFileLoadsWithTheNewDefaults(t *testing.T) {
	// A file from before the Settings page: none of the new fields.
	path := writeFile(t, `{"provider":"claudecode","models":{"claudecode":"haiku"},"chosen":true}`)
	s, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Vim {
		t.Error("vim should default to on for an old file")
	}
	if s.PollEvery() != 3*time.Second || s.PollSeconds != DefaultPollSeconds {
		t.Errorf("poll = %d (%v)", s.PollSeconds, s.PollEvery())
	}
	if s.Editor != "" {
		t.Errorf("editor = %q", s.Editor)
	}
	if s.LeadPrompt() != "~/.claude/lead-prompt.md" || s.LeadPromptFile != DefaultLeadPromptFile {
		t.Errorf("lead prompt = %q", s.LeadPromptFile)
	}
	if s.Provider != ClaudeCode || s.Model(ClaudeCode) != "haiku" {
		t.Errorf("the old fields were lost: %+v", s)
	}
}

// An old file has no context thresholds: it gets the defaults, and a saved
// threshold is kept.
func TestContextThresholdsDefaultAndRoundTrip(t *testing.T) {
	s, err := LoadSettings(writeFile(t, `{"provider":"claudecode","vim":false}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.ContextWrapAt() != 150_000 || s.ContextCloseAt() != 250_000 {
		t.Errorf("old file: wrap %d, close %d", s.ContextWrapAt(), s.ContextCloseAt())
	}
	if d := DefaultSettings(); d.ContextWrap != 150_000 || d.ContextClose != 250_000 {
		t.Errorf("defaults: %+v", d)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	s.ContextWrap, s.ContextClose = 200_000, 400_000
	if err := SaveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSettings(path)
	if err != nil || got.ContextWrapAt() != 200_000 || got.ContextCloseAt() != 400_000 {
		t.Errorf("round trip: %+v, %v", got, err)
	}
}

func TestMissingFileGivesTheDefaults(t *testing.T) {
	s, err := LoadSettings(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || !s.Vim || s.PollSeconds != 3 || s.LeadPrompt() != DefaultLeadPromptFile {
		t.Errorf("defaults = %+v, %v", s, err)
	}
}

func TestEveryNewFieldRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := DefaultSettings()
	s.Vim = false
	s.PollSeconds = 7
	s.Editor = "code -w"
	s.LeadPromptFile = "~/notes/lead.md"
	if err := SaveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Vim || got.PollSeconds != 7 || got.Editor != "code -w" || got.LeadPromptFile != "~/notes/lead.md" {
		t.Errorf("round trip lost a field: %+v", got)
	}
}

func TestVimOffInTheFileIsKeptNotReplacedByTheDefault(t *testing.T) {
	// The default is "on", so an explicit false must win over it.
	s, err := LoadSettings(writeFile(t, `{"provider":"anthropic","vim":false}`))
	if err != nil || s.Vim {
		t.Errorf("vim = %v, %v", s.Vim, err)
	}
}

func TestPollEveryStaysInRange(t *testing.T) {
	cases := map[int]time.Duration{0: 3 * time.Second, -4: 2 * time.Second, 1: 2 * time.Second, 5: 5 * time.Second, 99: 10 * time.Second}
	for secs, want := range cases {
		if got := (Settings{PollSeconds: secs}).PollEvery(); got != want {
			t.Errorf("PollSeconds %d: %v, want %v", secs, got, want)
		}
	}
}

func TestCloneSharesNoMaps(t *testing.T) {
	a := DefaultSettings()
	a.Models["x"] = "1"
	b := a.Clone()
	b.Models["x"] = "2"
	b.Efforts["x"] = "high"
	if a.Models["x"] != "1" || a.Efforts["x"] != "" {
		t.Errorf("the original changed: %+v", a)
	}
	if got := (Settings{}).Clone(); got.Models == nil || got.Efforts == nil {
		t.Error("a clone of empty settings must have maps it can write to")
	}
}

func TestQuietMinutesDefaultsToTwentyAndZeroTurnsItOff(t *testing.T) {
	s, err := LoadSettings(writeFile(t, `{"provider":"anthropic"}`))
	if err != nil || s.QuietMinutes != DefaultQuietMinutes || s.QuietAfter() != 20*time.Minute {
		t.Errorf("a file without the key: %d, %v, %v", s.QuietMinutes, s.QuietAfter(), err)
	}
	s, err = LoadSettings(writeFile(t, `{"provider":"anthropic","quiet_minutes":0}`))
	if err != nil || s.QuietMinutes != 0 || s.QuietAfter() != 0 {
		t.Errorf("an explicit 0 must stay off: %d, %v, %v", s.QuietMinutes, s.QuietAfter(), err)
	}
	s.QuietMinutes = -5
	if s.QuietAfter() != 0 {
		t.Error("a negative value should mean off")
	}
}

// The summary model: side chats and summaries use a
// smaller model by default, on Claude Code only; "off" keeps the user's own.
func TestSmallModelDefaultsToHaikuOnClaudeCodeOnly(t *testing.T) {
	s := DefaultSettings()
	if got := s.SmallModel(ClaudeCode); got != "haiku" {
		t.Errorf("default small model = %q, want haiku", got)
	}
	if got := s.SmallModel(Codex); got != "" {
		t.Errorf("Codex got the Claude Code name %q", got)
	}
	s.SummaryModel = "sonnet"
	if got := s.SmallModel(ClaudeCode); got != "sonnet" {
		t.Errorf("chosen small model = %q", got)
	}
	s.SummaryModel = SummaryModelOff
	if got := s.SmallModel(ClaudeCode); got != "" {
		t.Errorf("off still returned %q", got)
	}
}

func TestAnOldSettingsFileGetsTheSummaryModelDefaultAndOffSurvivesASave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"provider":"claudecode","models":{},"vim":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(path)
	if err != nil || s.SmallModel(ClaudeCode) != "haiku" {
		t.Fatalf("old file: %+v %v", s, err)
	}
	s.SummaryModel = SummaryModelOff
	if err := SaveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = LoadSettings(path)
	if err != nil || s.SmallModel(ClaudeCode) != "" || s.SummaryModel != SummaryModelOff {
		t.Errorf("after save and load: %+v %v", s, err)
	}
}

func TestAgentModelSettingDefaultsToSonnetAndDefaultPassesNoModel(t *testing.T) {
	s := DefaultSettings()
	if got := s.NewAgentModel(); got != "sonnet" {
		t.Errorf("default = %q", got)
	}
	s.AgentModel = "opus"
	if got := s.NewAgentModel(); got != "opus" {
		t.Errorf("opus = %q", got)
	}
	s.AgentModel = AgentModelDefault
	if got := s.NewAgentModel(); got != "" {
		t.Errorf("default must pass no --model, got %q", got)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"provider":"claudecode","models":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if old, err := LoadSettings(path); err != nil || old.NewAgentModel() != "sonnet" {
		t.Errorf("an old file: %+v %v", old, err)
	}
}

// The "ui" setting is gone (the one screen is the only screen), but a file that
// still has it must load, and saving drops it.
func TestAnOldUISettingIsIgnoredAndDroppedOnTheNextSave(t *testing.T) {
	for _, value := range []string{"one", "old", "something else"} {
		path := writeFile(t, `{"provider":"codex","chosen":true,"ui":"`+value+`"}`)
		s, err := LoadSettings(path)
		if err != nil {
			t.Fatalf("ui %q: %v", value, err)
		}
		if s.Provider != Codex {
			t.Errorf("ui %q: the other settings were lost: %+v", value, s)
		}
		if err := SaveSettings(path, s); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), `"ui"`) {
			t.Errorf("ui %q: saving kept the ui line:\n%s", value, data)
		}
	}
}

func TestAgentEffortSettingDefaultsToNoneAndOnlyLevelsPass(t *testing.T) {
	s := DefaultSettings()
	if got := s.NewAgentEffort(); got != "" {
		t.Errorf("default = %q", got)
	}
	for _, level := range AgentEffortLevels {
		s.AgentEffort = level
		if got := s.NewAgentEffort(); got != level {
			t.Errorf("%s = %q", level, got)
		}
	}
	for _, bad := range []string{"extreme", "--x", "HIGH", " high"} {
		s.AgentEffort = bad
		if got := s.NewAgentEffort(); got != "" {
			t.Errorf("%q gave the flag value %q", bad, got)
		}
	}
	// saved, then loaded; and the key is left out of the file when it is none
	path := filepath.Join(t.TempDir(), "settings.json")
	s.AgentEffort = "xhigh"
	if err := SaveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	if back, err := LoadSettings(path); err != nil || back.AgentEffort != "xhigh" {
		t.Errorf("after save and load: %+v %v", back, err)
	}
	s.AgentEffort = ""
	if err := SaveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "agent_effort") {
		t.Errorf("an empty effort was written:\n%s", data)
	}
	// a file from before the setting existed loads with none
	if err := os.WriteFile(path, []byte(`{"provider":"claudecode","models":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if old, err := LoadSettings(path); err != nil || old.NewAgentEffort() != "" {
		t.Errorf("an old file: %+v %v", old, err)
	}
}

func TestValidAgentModelName(t *testing.T) {
	for _, ok := range []string{"sonnet", "claude-opus-4-1", "claude-sonnet-4-5@20250929", "my_model.v2", "x:1", "9lives"} {
		if !ValidAgentModelName(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", " ", "two words", "-x", ".x", "a;b", "a|b", "a&b", "$(x)", "`x`", "a'b", `a"b`, "[1m]", "a/b", "a\nb", "a>b", "*"} {
		if ValidAgentModelName(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

// A settings.json an older Arbor saved with the queue's keys loads: the keys
// are ignored, every other setting is kept, and the weekly hard stop (the
// autopilot's) carries the old queue_hard_ceiling value, the one queue setting
// the autopilot still uses. A new hard_ceiling wins over it.
func TestOldQueueKeysInTheSettingsFileAreIgnored(t *testing.T) {
	path := writeFile(t, `{"vim":false,"queue_identity":"Night worker","queue_max_agents":3,"queue_week_ceiling":70,`+
		`"queue_five_hour_ceiling":80,"queue_hard_ceiling":95,"queue_check_minutes":30,"queue_review_off":true}`)
	s, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Vim {
		t.Error("an ordinary setting next to the old keys was lost")
	}
	if s.HardStop() != 95 {
		t.Errorf("hard stop = %d, want the old queue_hard_ceiling, 95", s.HardStop())
	}
	for _, c := range []struct {
		file string
		want int
	}{
		{`{"queue_hard_ceiling":92}`, 92},
		{`{"queue_hard_ceiling":92,"hard_ceiling":85}`, 85},
		{`{"queue_hard_ceiling":0}`, DefaultHardCeiling},
		{`{"queue_hard_ceiling":"high"}`, DefaultHardCeiling},
		{`{"queue_hard_ceiling":250}`, 100},
		{`{}`, DefaultHardCeiling},
	} {
		got, err := LoadSettings(writeFile(t, c.file))
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		if got.HardStop() != c.want {
			t.Errorf("%s: hard stop = %d, want %d", c.file, got.HardStop(), c.want)
		}
	}
	if err := SaveSettings(path, s); err != nil {
		t.Fatalf("saving after loading an old file: %v", err)
	}
	if _, err := LoadSettings(path); err != nil {
		t.Errorf("reload: %v", err)
	}
}

func TestHardStopIsTheSettingOrTheDefault(t *testing.T) {
	for _, c := range []struct{ set, want int }{{0, DefaultHardCeiling}, {-3, DefaultHardCeiling}, {85, 85}, {100, 100}, {250, 100}} {
		if got := (Settings{HardCeiling: c.set}).HardStop(); got != c.want {
			t.Errorf("HardCeiling %d: HardStop = %d, want %d", c.set, got, c.want)
		}
	}
}
