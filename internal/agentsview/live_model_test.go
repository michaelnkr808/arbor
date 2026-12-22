package agentsview

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestTheModelIsReadWithTheTimeOfItsLine(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, "claude.jsonl")
	writeModelLines(t, claude,
		`{"type":"assistant","timestamp":"2026-12-20T09:00:00.000Z","message":{"model":"claude-sonnet-4-5","content":[]}}`,
		`{"type":"assistant","timestamp":"2026-12-20T09:05:30.250Z","message":{"model":"claude-opus-5-5","content":[]}}`,
	)
	codex := filepath.Join(dir, "rollout.jsonl")
	writeModelLines(t, codex,
		`{"timestamp":"2026-12-20T10:00:00.000Z","type":"turn_context","payload":{"cwd":"/x","model":"gpt-5.4"}}`,
		`{"timestamp":"2026-12-20T10:02:00.000Z","type":"turn_context","payload":{"cwd":"/x","model":"gpt-5.5"}}`,
	)
	path := func(p string) func() string { return func() string { return p } }
	targets := []tokenTarget{
		{Key: programs.ClaudeKey("a"), Path: path(claude)},
		{Key: programs.CodexKey("b"), Path: path(codex), Codex: true},
	}
	names, times := readModelsAt(&modelCache{}, &tokens.Cache{}, targets)
	if names[programs.ClaudeKey("a")] != "claude-opus-5-5" || !times[programs.ClaudeKey("a")].Equal(time.Date(2026, 12, 20, 9, 5, 30, 250e6, time.UTC)) {
		t.Errorf("claude: %q at %v", names[programs.ClaudeKey("a")], times[programs.ClaudeKey("a")])
	}
	if names[programs.CodexKey("b")] != "gpt-5.5" || !times[programs.CodexKey("b")].Equal(time.Date(2026, 12, 20, 10, 2, 0, 0, time.UTC)) {
		t.Errorf("codex: %q at %v", names[programs.CodexKey("b")], times[programs.CodexKey("b")])
	}
}

func TestOnlyAModelItsProgramTakesIsGivenToTheRecord(t *testing.T) {
	s, _, _, _ := newState(t)
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	s.agents.Models = map[string]string{
		"claude:a": "claude-opus-5-5", "claude:b": "two words", "codex:c": "gpt-5.5",
		"grok:d": "grok-4", "opencode:e": "big-pickle", "opencode:f": "opencode/big-pickle", "claude:g": "claude-haiku-4-5",
	}
	s.agents.ModelsAt = map[string]time.Time{"claude:a": at, "claude:b": at, "codex:c": at, "grok:d": at, "opencode:e": at, "opencode:f": at}
	for _, c := range []struct{ key, runtime, want string }{
		{"claude:a", tree.RuntimeClaude, "claude-opus-5-5"},
		{"claude:b", tree.RuntimeClaude, ""},
		{"codex:c", tree.RuntimeCodex, "gpt-5.5"},
		{"grok:d", "grok", ""},
		{"opencode:e", "opencode", ""},
		{"opencode:f", "opencode", "opencode/big-pickle"},
		{"claude:g", tree.RuntimeClaude, ""},
	} {
		if got, when := s.liveModel(c.key, c.runtime); got != c.want || (got != "" && !when.Equal(at)) {
			t.Errorf("%s: %q at %v, want %q", c.key, got, when, c.want)
		}
	}
}

func TestAProgramsModelIsKeptWithTheTimeOfItsAnswer(t *testing.T) {
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	figs := map[string]tokens.Figure{"opencode:a": {Model: "opencode/big-pickle", LastActive: at}, "opencode:b": {LastActive: at}}
	times := map[string]time.Time{}
	mergeProgramTimes(figs, times)
	if len(times) != 1 || !times["opencode:a"].Equal(at) {
		t.Errorf("times %v", times)
	}
}
