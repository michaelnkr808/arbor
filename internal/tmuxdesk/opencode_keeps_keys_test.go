package tmuxdesk

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func unsetNames(args []string) []string {
	var out []string
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-u" {
			out = append(out, args[i+1])
		}
	}
	return out
}

func TestAnOpenCodeStartKeepsEveryKeyVariable(t *testing.T) {
	all := keys.AllKeyVariables()
	for _, name := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "CODEX_API_KEY", "XAI_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS", "META_API_KEY"} {
		if !slices.Contains(all, name) {
			t.Fatalf("%s is not a key variable: %v", name, all)
		}
	}
	for _, o := range []StartOptions{
		{Program: ProgramOpenCode, Dir: "/work/proj"},
		{Program: ProgramOpenCode, Dir: "/work/proj", Model: "opencode/big-pickle", openCodeConfig: "/h/oc.json", ExtraEnv: map[string]string{"ARBOR_A": "1"}},
		{Program: ProgramOpenCode, Dir: "/work/proj", ExtraFlags: []string{"FOO=1"}},
	} {
		for _, name := range unsetNames(startArgs("agent-1", "/bin/opencode", o)) {
			if slices.Contains(all, name) {
				t.Errorf("%+v: the start unsets %s", o, name)
			}
		}
	}
}

func TestAnOpenCodeStartStillUnsetsArborsOwnNames(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s")
	t.Setenv("AI_AGENT", "x")
	got := unsetNames(startArgs("agent-1", "/bin/opencode", StartOptions{Program: ProgramOpenCode, Dir: "/work/proj", Resume: "r", unset: []string{"SERVER_ONLY_X"}}))
	for _, name := range append(childEnvNames(), "SERVER_ONLY_X", "CLAUDECODE", "AI_AGENT") {
		if !slices.Contains(got, name) {
			t.Errorf("%s is not unset: %v", name, got)
		}
	}
}

func TestEveryOtherProgramsStartUnsetsTheKeysItDidBefore(t *testing.T) {
	shared := []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY", "CODEX_API_KEY", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"}
	own := map[string][]string{
		programs.IDClaudeCode:  nil,
		programs.IDCodex:       nil,
		programs.IDGrok:        {"XAI_API_KEY", "GROK_CODE_XAI_API_KEY", "CURSOR_API_KEY"},
		programs.IDAntigravity: {"AGY_ADC_AUTH", "GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_CLOUD_PROJECT", "GOOGLE_GEMINI_BASE_URL", "GOOGLE_GENAI_USE_VERTEXAI", "GOOGLE_GENAI_USE_ENTERPRISE"},
		programs.IDMuse:        {"META_API_KEY", "LLAMA_API_KEY"},
	}
	seen := 0
	for _, k := range programs.All() {
		if k.IsOpenCode() {
			if !k.Launch().KeepsKeys {
				t.Errorf("the OpenCode row does not keep the keys")
			}
			continue
		}
		extra, ok := own[k.ID]
		if !ok {
			t.Errorf("%s: a row this test does not know", k.Name)
			continue
		}
		seen++
		if k.Launch().KeepsKeys {
			t.Errorf("%s keeps the keys", k.Name)
		}
		got := unsetNames(startArgs("agent-1", "/bin/prog", StartOptions{Program: k.Program, Dir: "/work/proj"}))
		if want := append(slices.Clone(shared), extra...); !slices.Equal(got, want) {
			t.Errorf("%s unsets %v, want %v", k.Name, got, want)
		}
	}
	if seen != len(own) {
		t.Errorf("saw %d rows, want %d", seen, len(own))
	}
}
