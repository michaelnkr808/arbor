package common

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Tests of the pure helpers in this package. The ones that need the whole
// Model stay in internal/app.

func TestQuotedTitleCapAndQuotes(t *testing.T) {
	long := strings.Repeat("x", 200)
	got := Quoted(long)
	if want := `"` + strings.Repeat("x", MaxTitleRunes) + `…"`; got != want {
		t.Errorf("long title: %d chars, want the %d-character cap", len([]rune(got)), MaxTitleRunes)
	}
	if got := Quoted(`say "hi" now`); got != `"say 'hi' now"` {
		t.Errorf("quotes = %q", got)
	}
}

// ---- words ----

func TestClaudeStateWords(t *testing.T) {
	want := map[string]string{
		"": "starting", "working": "working", "needs-you": "needs you", "idle": "idle",
		"done": "done", "failed": "failed", "stopped": "stopped", "odd": "unknown",
	}
	for state, words := range want {
		if got := ClaudeStateWords(state); got != words {
			t.Errorf("claudeStateWords(%q) = %q, want %q", state, got, words)
		}
	}
}

func TestPausedAgentNodeSaysPaused(t *testing.T) {
	n := &tree.Node{Type: tree.NodeAgent, Status: tree.StatusIdle, ClaudeState: "paused", Paused: true}
	if got := NodeStateWords(n); got != "paused" {
		t.Errorf("got %q, want paused", got)
	}
}

func TestNodeStateWordsForUnknownStatus(t *testing.T) {
	n := &tree.Node{Status: "paused"}
	if got := NodeStateWords(n); got != "paused" {
		t.Errorf("got %q, want the status name", got)
	}
	n.Status = tree.StatusIdle
	if got := NodeStateWords(n); got != "idle" {
		t.Errorf("idle = %q", got)
	}
}

func TestEditorCommandUsesEDITORAndFallsBackToVi(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "code -w")
	if got := EditorCommand("", "/x/y.md").Args; strings.Join(got, "|") != "code|-w|/x/y.md" {
		t.Errorf("args = %q", got)
	}
	t.Setenv("EDITOR", "")
	t.Setenv("PATH", t.TempDir()) // no nvim
	if got := EditorCommand("", "/x/y.md").Args; strings.Join(got, "|") != "vi|/x/y.md" {
		t.Errorf("args = %q", got)
	}
}

func TestSlugifyTable(t *testing.T) {
	cases := map[string]string{
		"../x":        "x",
		"a/b":         "a-b",
		"-x":          "x",
		"..":          "",
		"--":          "",
		"Daily Plan!": "daily-plan",
	}
	for in, want := range cases {
		if got := Slugify(in, 40); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEditorCommandDropsAIKeys(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-secret")
	t.Setenv("GEMINI_API_KEY", "sk-secret2")
	cmd := EditorCommand("code -w", "/tmp/x")
	if cmd.Env == nil {
		t.Fatal("Env is nil, so the editor would inherit everything")
	}
	var path, home bool
	for _, kv := range cmd.Env {
		name, _, _ := strings.Cut(kv, "=")
		if slices.Contains(keys.StrippedEnv(), name) {
			t.Errorf("editor env still has %s", name)
		}
		path = path || name == "PATH"
		home = home || name == "HOME"
	}
	if !path || !home {
		t.Errorf("PATH/HOME missing: path=%v home=%v", path, home)
	}
}
