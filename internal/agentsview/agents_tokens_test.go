package agentsview

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

// Sample files here are invented, in the documented shape.

func tsAgo(d time.Duration) string {
	return time.Now().Add(-d).UTC().Format("2006-01-02T15:04:05.000Z")
}

func putFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTokensReadForListedAgentsOnly(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	codexDir := filepath.Join(home, ".codex")
	t.Setenv("CODEX_HOME", codexDir)
	sessions := []claudecode.Session{
		{ID: "ab", SessionID: "sess-1", Cwd: cwd, Kind: claudecode.KindInteractive},
		{ID: "cd", SessionID: "sess-2", Cwd: cwd, Kind: claudecode.KindInteractive}, // a plain terminal: left alone
		{ID: "ef", SessionID: "sess-3", Cwd: cwd, Kind: claudecode.KindInteractive}, // in tmux
		{ID: "gh", SessionID: "sess-4", Cwd: cwd, Kind: claudecode.KindInteractive}, // no file
	}
	line := fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"usage":{"input_tokens":2,"cache_creation_input_tokens":10000,"cache_read_input_tokens":28000,"cache_creation":{"ephemeral_1h_input_tokens":10000}}}}`+"\n", tsAgo(2*time.Hour))
	for _, id := range []string{"sess-1", "sess-2", "sess-3"} {
		putFile(t, filepath.Join(claudeSessionDir(home, cwd), id+".jsonl"), line)
	}
	meta := fmt.Sprintf(`{"type":"session_meta","payload":{"id":"thr-1","cwd":%q,"originator":"codex-tui","source":"cli"}}`+"\n", cwd)
	count := fmt.Sprintf(`{"timestamp":"%s","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":25840},"model_context_window":258400}}}`+"\n", tsAgo(time.Minute))
	putFile(t, filepath.Join(codexDir, "sessions", "2026", "11", "12", "rollout-2026-11-12T10-00-00-thr-1.jsonl"), meta+count)

	targets := tokenTargets(home, codexHome(home), sessions, map[string]string{"ab": "tm0", "ef": "tm"}, []CodexPane{{Name: "cx", Path: cwd}})
	got, _ := readFiles(&tokens.Cache{}, targets)

	if len(got) != 3 {
		t.Fatalf("figures = %+v", got)
	}
	if f := got["claude:ab"]; f.Tokens != 38002 || f.Text() != "38k" || !f.Cold(time.Now()) {
		t.Errorf("claude:ab = %+v", f)
	}
	if _, ok := got["claude:cd"]; ok {
		t.Error("a terminal session must not be read")
	}
	if _, ok := got["claude:gh"]; ok {
		t.Error("a session with no file shows nothing")
	}
	if f := got["codex:cx"]; f.Text() != "10%" || f.Cold(time.Now()) {
		t.Errorf("codex:cx = %+v", f)
	}
}

func TestMarkTokensOnRow(t *testing.T) {
	m, _, _, _ := newState(t)
	m.agents.Tokens = map[string]tokens.Figure{
		"claude:ab": {Tokens: 38002, LastActive: time.Now().Add(-2 * time.Hour), CacheTTL: time.Hour},
		"claude:cd": {Tokens: 12152, LastActive: time.Now().Add(-2 * time.Hour), CacheTTL: time.Hour, Compacted: true},
	}
	r := Row{Key: "claude:ab"}
	m.markTokens(&r)
	if r.Context != "38k" || !r.Cold || r.Compacted {
		t.Errorf("row = %+v", r.AgentRow)
	}
	r = Row{Key: "claude:cd"}
	m.markTokens(&r)
	if r.Context != "12k" || r.Cold || !r.Compacted {
		t.Errorf("compacted row = %+v", r.AgentRow)
	}
	r = Row{Key: "claude:none"}
	m.markTokens(&r)
	if r.Context != "" || r.Cold {
		t.Errorf("no figure row = %+v", r.AgentRow)
	}
}
