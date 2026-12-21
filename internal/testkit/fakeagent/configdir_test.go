package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTurn(t *testing.T, home string) *agent {
	t.Helper()
	a := &agent{home: home, cwd: "/work/demo", sessionID: "sess-1", started: time.Now()}
	a.write("user", "question")
	a.write("assistant", "reply")
	return a
}

func TestTranscriptGoesToConfigDirWhenSet(t *testing.T) {
	home, cfg := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	a := writeTurn(t, home)
	want := filepath.Join(cfg, "projects", slug("/work/demo"), "sess-1.jsonl")
	if got := a.transcript("sess-1"); got != want {
		t.Fatalf("transcript = %q, want %q", got, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("transcript not written in the config folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); !os.IsNotExist(err) {
		t.Fatalf("something was written under $HOME/.claude: %v", err)
	}
}

func TestTranscriptGoesUnderHomeWhenConfigDirUnset(t *testing.T) {
	for _, v := range []string{"", "relative/dir"} {
		home := t.TempDir()
		t.Setenv("CLAUDE_CONFIG_DIR", v)
		a := writeTurn(t, home)
		want := filepath.Join(home, ".claude", "projects", slug("/work/demo"), "sess-1.jsonl")
		if got := a.transcript("sess-1"); got != want {
			t.Fatalf("CLAUDE_CONFIG_DIR=%q: transcript = %q, want %q", v, got, want)
		}
		if _, err := os.Stat(want); err != nil {
			t.Fatalf("CLAUDE_CONFIG_DIR=%q: transcript not written: %v", v, err)
		}
	}
}
