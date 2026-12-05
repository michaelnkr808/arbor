package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// Resume only continues a session that belongs to the agent's own folder.
func TestResumeSessionRefusesAConversationFromAnotherFolder(t *testing.T) {
	s, h, _, _ := newState(t)
	h.home = t.TempDir()
	wt := filepath.Join(t.TempDir(), "wt")
	other := filepath.Join(t.TempDir(), "owners")
	for _, d := range []string{wt, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Claude: the user's session lives in the user's folder, not the worktree's.
	writeLines(t, filepath.Join(claudeSessionDir(h.home, other), "owner-sess.jsonl"), `{}`)
	writeLines(t, filepath.Join(claudeSessionDir(h.home, wt), "own-sess.jsonl"), `{}`)
	if _, err := s.resumeSession(tree.RuntimeClaude, "owner-sess", wt); err == nil || !strings.Contains(err.Error(), "does not belong") {
		t.Errorf("the user's session was accepted: %v", err)
	}
	if id, err := s.resumeSession(tree.RuntimeClaude, "own-sess", wt); err != nil || id != "own-sess" {
		t.Errorf("own session = %q, %v", id, err)
	}
	// Codex: the thread comes from the folder; a thread that ran elsewhere is never used,
	// whatever id was saved.
	codexDay := filepath.Join(h.home, ".codex", "sessions", "2026", "11", "11")
	t.Setenv("CODEX_HOME", "")
	writeLines(t, filepath.Join(codexDay, "rollout-2026-11-11T10-00-00-own.jsonl"), metaLine("own-thread", wt, `"originator":"codex-tui","source":"cli"`))
	writeLines(t, filepath.Join(codexDay, "rollout-2026-11-11T11-00-00-owner.jsonl"), metaLine("owner-thread", other, `"originator":"codex-tui","source":"cli"`))
	if id, err := s.resumeSession(tree.RuntimeCodex, "owner-thread", wt); err != nil || id != "own-thread" {
		t.Errorf("codex thread = %q, %v; want the one that ran in the worktree", id, err)
	}
	empty := filepath.Join(t.TempDir(), "none")
	if _, err := s.resumeSession(tree.RuntimeCodex, "owner-thread", empty); err == nil {
		t.Error("a Codex thread from another folder was resumed")
	}
}
