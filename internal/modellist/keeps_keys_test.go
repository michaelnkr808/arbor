package modellist

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestOpenCodesModelReadKeepsTheKeysAndCodexsDoesNot(t *testing.T) {
	kept := []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "CODEX_API_KEY", "XAI_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS", "META_API_KEY", "OPENROUTER_API_KEY", "OPENCODE_API_KEY"}
	for _, k := range kept {
		t.Setenv(k, "sk-test-not-a-key")
	}
	t.Setenv("ARBOR_ROOT", "/a")
	t.Setenv("ARBOR_SECRET_TOKEN", "sk-test-not-a-key")
	t.Setenv("TMUX", "/t,1,0")
	open := envNames(cleanEnv(openCode()))
	for _, k := range kept {
		if open[k] != "sk-test-not-a-key" {
			t.Errorf("OpenCode's read lost %s", k)
		}
	}
	for _, k := range []string{"ARBOR_ROOT", "ARBOR_SECRET_TOKEN", "TMUX"} {
		if _, ok := open[k]; ok {
			t.Errorf("OpenCode's read got %s", k)
		}
	}
	codex := envNames(cleanEnv(programs.ByID(programs.IDCodex)))
	for _, k := range append(kept, "ARBOR_ROOT", "ARBOR_SECRET_TOKEN", "TMUX") {
		if _, ok := codex[k]; ok {
			t.Errorf("Codex's read got %s", k)
		}
	}
}

func TestOpenCodesModelReadGetsNoSessionNamesOfArborOrAnotherAgent(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test-not-a-key")
	own := []string{"CLAUDE_CODE_MESSAGING_TOKEN", "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_USE_BEDROCK", "CLAUDECODE", "AI_AGENT",
		"CLAUDE_PLUGIN_ROOT", "CLAUDE_ENV_FILE", "CODEX_COMPANION_TOKEN", "ARBOR_AGENT_KEY", "ARBOR_ROOT"}
	for _, k := range own {
		t.Setenv(k, "x")
	}
	got := envNames(cleanEnv(openCode()))
	if got["OPENAI_API_KEY"] != "sk-test-not-a-key" {
		t.Errorf("the key variable did not reach OpenCode's read")
	}
	for _, k := range own {
		if _, ok := got[k]; ok {
			t.Errorf("%s reached OpenCode's read", k)
		}
	}
}
