package keys

import (
	"slices"
	"strings"
	"testing"
)

func TestChildStripListKeepsDocumentedSettingsAndDropsSessionPlumbing(t *testing.T) {
	dropped := []string{
		"CLAUDECODE", "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_MESSAGING_SOCKET", "CLAUDE_CODE_ENTRYPOINT",
		"CODEX_COMPANION_SESSION_ID", "CODEX_COMPANION_ANYTHING",
	}
	for _, n := range dropped {
		if !ChildStripped(n) {
			t.Errorf("%s should be stripped from a child session", n)
		}
	}
	for _, n := range []string{"CLAUDE_CODE_MAX_OUTPUT_TOKENS", "PATH", "HOME", "CLAUDE_CONFIG_DIR", "CODEX_HOME"} {
		if ChildStripped(n) {
			t.Errorf("%s should pass through to a child session", n)
		}
	}
}

func TestChildEnvironAppliesBothListsAndKeepsStrippedEnvSeparate(t *testing.T) {
	before := slices.Clone(StrippedEnv())
	for _, kv := range []string{
		"CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=x", "CLAUDE_CODE_MAX_OUTPUT_TOKENS=9",
		"CODEX_COMPANION_X=1", "ANTHROPIC_API_KEY=sk", "CLAUDE_CODE_USE_BEDROCK=1",
		"CLAUDE_CODE_USE_VERTEX=1", "CLAUDE_CODE_USE_FOUNDRY=1",
	} {
		name, val, _ := strings.Cut(kv, "=")
		t.Setenv(name, val)
	}
	var got []string
	for _, kv := range ChildEnviron() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "CLAUDE") || strings.HasPrefix(name, "CODEX_COMPANION") || name == "ANTHROPIC_API_KEY" {
			got = append(got, kv)
		}
	}
	want := []string{"CLAUDE_CODE_MAX_OUTPUT_TOKENS=9"}
	if !slices.Equal(got, want) {
		t.Errorf("child env = %v, want %v", got, want)
	}
	// The plain list is unchanged: the child list is not mixed into it.
	if !slices.Equal(before, StrippedEnv()) || slices.Contains(StrippedEnv(), "CLAUDECODE") {
		t.Errorf("StrippedEnv changed: %v", StrippedEnv())
	}
	if ChildEnviron() == nil {
		t.Error("ChildEnviron is nil")
	}
}

// Every variable a live Claude Code session exports to its children (read from
// a real `env` inside one) is dropped, except the user's own settings.
func TestChildStripListCoversWhatClaudeCodeExports(t *testing.T) {
	for _, name := range []string{"AI_AGENT", "CLAUDECODE", "CLAUDE_CODE_BRIDGE_SESSION_ID", "CLAUDE_CODE_CHILD_SESSION",
		"CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_EXECPATH", "CLAUDE_CODE_MESSAGING_SOCKET", "CLAUDE_CODE_MESSAGING_TOKEN",
		"CLAUDE_CODE_SESSION_ATTENDED", "CLAUDE_CODE_SESSION_ID", "CLAUDE_EFFORT", "CLAUDE_PID", "CLAUDE_PLUGIN_DATA",
		"CODEX_COMPANION_SESSION_ID", "CODEX_COMPANION_TRANSCRIPT_PATH"} {
		if !ChildStripped(name) {
			t.Errorf("%s is not stripped from a child", name)
		}
	}
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "HOME", "CLAUDE_CODE_MAX_OUTPUT_TOKENS"} {
		if ChildStripped(name) {
			t.Errorf("%s must be kept", name)
		}
	}
}
