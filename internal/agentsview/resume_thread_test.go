package agentsview

import (
	"path/filepath"
	"testing"
)

// A paused Codex agent branch is itself a fork, so resuming must find its
// thread even though CodexThread (for forking an agent) skips forks.
func TestCodexResumeThreadAcceptsAForkButNotAnExecThread(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(t.TempDir(), "wt")
	day := filepath.Join(home, "sessions", "2026", "11", "11")
	writeLines(t, filepath.Join(day, "rollout-2026-11-11T09-00-00-aaa.jsonl"),
		metaLine("aaa", dir, `"originator":"codex-tui","source":"cli","forked_from_id":"parent"`))
	writeLines(t, filepath.Join(day, "rollout-2026-11-11T10-00-00-bbb.jsonl"),
		metaLine("bbb", dir, `"originator":"codex_exec","source":"exec"`))
	if id, _ := CodexThread(home, dir); id != "" {
		t.Errorf("CodexThread took a fork: %q", id)
	}
	if id, _ := CodexResumeThread(home, dir); id != "aaa" {
		t.Errorf("CodexResumeThread = %q, want the fork aaa (the newer exec thread is not an agent's)", id)
	}
}
