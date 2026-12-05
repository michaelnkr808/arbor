package agentops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
)

// A summary runs `claude -p` on the owner's subscription. With every API key
// variable set in Arbor's own environment, the claude it starts for a summary
// (built by the real NewProvider, as the fold does) must see none of them.
// The claude here is the headless package's fake script: it records its
// environment and replays two canned lines; no model is called.
func TestASummaryChildGetsNoAPIKeyVariables(t *testing.T) {
	bin := t.TempDir()
	script, err := os.ReadFile(filepath.Join("..", "llm", "headless", "testdata", "claude"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "claude"), script, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	dir := t.TempDir()
	stream := filepath.Join(dir, "stream.jsonl")
	lines := `{"type":"system","subtype":"init","apiKeySource":"none","session_id":"s-init"}` + "\n" +
		`{"type":"result","subtype":"success","is_error":false,"stop_reason":"end_turn","session_id":"s-new","result":"A short summary."}` + "\n"
	if err := os.WriteFile(stream, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("FAKE_STREAM", stream)
	// Hardcoded on purpose, like the headless test: dropping a name from the
	// code must not drop it from this check.
	names := []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "GEMINI_API_KEY",
		"GOOGLE_API_KEY", "CODEX_API_KEY", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"}
	names = append(names, keys.StrippedEnv()...)
	for _, name := range names {
		t.Setenv(name, "sentinel-not-a-real-key")
	}
	t.Setenv("ARBOR_KEEP_ME", "yes")

	p, err := NewProvider(keys.ClaudeCode, "haiku", "")
	if err != nil {
		t.Fatal(err)
	}
	req := llm.Request{ // shaped like the fold summary's request (agentfold.go)
		System:       "You are a coding agent's branch, about to be folded back. Answer in plain text.",
		Conversation: llm.FromHistory([]llm.Turn{{Role: string(llm.RoleUser), Text: "Summarize."}}),
		ChildEnv:     true,
		OneShot:      true,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var done bool
	for ev := range p.Stream(ctx, req) {
		switch ev.Kind {
		case llm.EventError:
			t.Fatalf("the summary failed: %v", ev.Err)
		case llm.EventDone:
			done = true
		default:
			// only the end matters here
		}
	}
	if !done {
		t.Fatal("the summary did not finish")
	}
	data, err := os.ReadFile(filepath.Join(dir, "env"))
	if err != nil {
		t.Fatal(err)
	}
	env := string(data)
	for _, name := range names {
		if strings.Contains(env, name+"=") {
			t.Errorf("%s reached the summary's claude", name)
		}
	}
	if strings.Contains(env, "sentinel-not-a-real-key") {
		t.Error("a key value reached the summary's claude")
	}
	if !strings.Contains(env, "ARBOR_KEEP_ME=yes") {
		t.Error("ordinary variables must pass through (the fake did not record the right run)")
	}
}
