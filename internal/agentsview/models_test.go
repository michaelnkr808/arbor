package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func writeModelLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	text := ""
	for _, l := range lines {
		text += l + "\n"
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheModelIsReadFromClaudeAndCodexConversationFiles(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, "claude.jsonl")
	writeModelLines(t, claude,
		`{"type":"user","message":{"role":"user","content":"say \"model\": \"gpt-9\" please"}}`,
		`{"type":"assistant","message":{"model":"claude-sonnet-4-5","content":[]}}`,
		`{"type":"assistant","message":{"model":"claude-opus-5-5","content":[]}}`,
		`{"type":"assistant","message":{"model":"<synthetic>","content":[]}}`,
	)
	codex := filepath.Join(dir, "rollout.jsonl")
	writeModelLines(t, codex,
		`{"type":"session_meta","payload":{"model_provider":"openai"}}`,
		`{"type":"turn_context","payload":{"cwd":"/x","model":"gpt-6-luna"}}`,
	)
	none := filepath.Join(dir, "none.jsonl")
	writeModelLines(t, none, `{"type":"user","message":{"role":"user","content":"hi"}}`)
	path := func(p string) func() string { return func() string { return p } }
	targets := []tokenTarget{
		{Key: programs.ClaudeKey("a"), Path: path(claude)},
		{Key: programs.CodexKey("b"), Path: path(codex), Codex: true},
		{Key: programs.ClaudeKey("c"), Path: path(none)},
		{Key: programs.ClaudeKey("d"), Path: path(filepath.Join(dir, "missing.jsonl"))},
	}
	cache := &modelCache{}
	got := readModels(cache, &tokens.Cache{}, targets)
	want := map[string]string{programs.ClaudeKey("a"): "claude-opus-5-5", programs.CodexKey("b"): "gpt-6-luna"}
	if len(got) != len(want) || got[programs.ClaudeKey("a")] != want[programs.ClaudeKey("a")] || got[programs.CodexKey("b")] != want[programs.CodexKey("b")] {
		t.Fatalf("got %v, want %v", got, want)
	}
	writeModelLines(t, claude, `{"type":"assistant","message":{"model":"claude-haiku-4-5","content":[]}}`)
	later := time.Now().Add(time.Second)
	if err := os.Chtimes(claude, later, later); err != nil {
		t.Fatal(err)
	}
	if got := readModels(cache, &tokens.Cache{}, targets); got[programs.ClaudeKey("a")] != "claude-haiku-4-5" {
		t.Errorf("a changed file is not read again: %v", got)
	}
	if got := readModels(cache, &tokens.Cache{}, targets[1:2]); len(cache.files) != 1 || got[programs.CodexKey("b")] != "gpt-6-luna" {
		t.Errorf("the cache keeps files no target names: %d", len(cache.files))
	}
}

func TestARowTakesTheModelThePollRead(t *testing.T) {
	m := &State{}
	m.agents.Models = map[string]string{programs.ClaudeKey("a"): "claude-opus-5-5"}
	row := Row{Key: programs.ClaudeKey("a")}
	m.markTokens(&row)
	if row.ShownModel != "claude-opus-5-5" {
		t.Errorf("%q", row.ShownModel)
	}
	other := Row{Key: programs.ClaudeKey("z")}
	m.markTokens(&other)
	if other.ShownModel != "" {
		t.Errorf("a row with no model read got %q", other.ShownModel)
	}
}

func TestAnOpenCodeRowTakesTheModelArborStartedItWith(t *testing.T) {
	m := &State{}
	m.agents.Started = map[string]StartedAgent{"oc": {Model: "anthropic/claude-sonnet-4-5"}}
	if got := m.openCodeRow(CodexPane{Name: "oc"}).ShownModel; got != "anthropic/claude-sonnet-4-5" {
		t.Errorf("%q", got)
	}
	if got := m.openCodeRow(CodexPane{Name: "other"}).ShownModel; got != "" {
		t.Errorf("an OpenCode row Arbor did not start got %q", got)
	}
}

func TestAHelpersModelNeverTakesTheLeadsRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lead.jsonl")
	writeModelLines(t, path,
		`{"type":"assistant","isSidechain":false,"message":{"model":"claude-opus-5-5","content":[{"type":"tool_use","name":"Agent","input":{"model":"haiku","prompt":"look"}}]}}`,
		`{"type":"progress","data":{"message":{"type":"assistant","message":{"model":"claude-haiku-4-5"}}}}`,
		`{"type":"assistant","isSidechain":true,"message":{"model":"claude-haiku-4-5","content":[]}}`,
		`{"type":"assistant","isSidechain":false,"agentId":"a1","message":{"model":"claude-sonnet-4-5","content":[]}}`,
		`{"type":"api-request","params":{"model":"claude-haiku-4-5"}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"done"}]}}`,
	)
	if got := transcriptModel(path); got != "claude-opus-5-5" {
		t.Errorf("the lead's row says %q", got)
	}
}

func TestARowKeepsItsModelWhileTheEndOfItsFileHasNone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "long.jsonl")
	writeModelLines(t, path, `{"type":"assistant","message":{"model":"claude-opus-5-5","content":[]}}`)
	target := []tokenTarget{{Key: programs.ClaudeKey("a"), Path: func() string { return path }}}
	cache := &modelCache{}
	if got := readModels(cache, &tokens.Cache{}, target); got[programs.ClaudeKey("a")] != "claude-opus-5-5" {
		t.Fatalf("first read %v", got)
	}
	var lines []string
	for i := 0; i < 2000; i++ {
		lines = append(lines, `{"type":"user","message":{"role":"user","content":"`+strings.Repeat("x", 100)+`"}}`)
	}
	writeModelLines(t, path, append([]string{`{"type":"assistant","message":{"model":"claude-opus-5-5","content":[]}}`}, lines...)...)
	later := time.Now().Add(time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if got := readModels(cache, &tokens.Cache{}, target); got[programs.ClaudeKey("a")] != "claude-opus-5-5" {
		t.Errorf("the model went away: %v", got)
	}
}
