package programs

import (
	"strings"
	"testing"
)

// The row key rule: each program's key word, its id read back, and the
// unknown row's own word, never Claude's or the "tmux:" a started Claude
// agent waits under.
func TestRowKeys(t *testing.T) {
	for _, c := range []struct {
		k    Kind
		want string
	}{{claudeCode, "claude:x"}, {codex, "codex:x"}, {openCode, "opencode:x"}, {unknown, "unknown:x"}, {ByRuntime("zzz"), "unknown:x"}, {ByRuntime(""), "claude:x"}} {
		key := c.k.RowKey("x")
		if key != c.want {
			t.Errorf("%s: key %q, want %q", c.k.Name, key, c.want)
		}
		got, id, ok := OfKey(key)
		if !ok || id != "x" || got.ID != c.k.ID {
			t.Errorf("%s: OfKey(%q) = %s %q %v", c.k.Name, key, got.Name, id, ok)
		}
		if id, ok := c.k.KeyID(key); !ok || id != "x" {
			t.Errorf("%s: KeyID %q %v", c.k.Name, id, ok)
		}
	}
	for _, key := range []string{"tmux:x", "node:p:1", "worker:a:b", "remote:x", "head:p", "worktree:/w", "x", ""} {
		if _, _, ok := OfKey(key); ok {
			t.Errorf("OfKey(%q) names a program", key)
		}
	}
	if k := ByRuntime("tmux"); strings.HasPrefix(k.RowKey("a"), "tmux:") || strings.HasPrefix(k.RowKey("a"), "claude:") {
		t.Errorf("an unknown word %q got key %q", "tmux", k.RowKey("a"))
	}
	if ClaudeKey("a") != "claude:a" || CodexKey("b") != "codex:b" || ClaudeKeyIDOf("claude:a") != "a" || ClaudeKeyIDOf("codex:a") != "codex:a" ||
		CodexKeyIDOf("codex:b") != "b" || !IsClaudeKey("claude:a") || IsClaudeKey("codex:a") || !IsCodexKey("codex:b") || IsCodexKey("claude:b") {
		t.Error("the Claude and Codex key helpers disagree with RowKey and KeyID")
	}
	if _, ok := ClaudeKeyID("unknown:a"); ok {
		t.Error("an unknown program's key read as Claude's")
	}
}
