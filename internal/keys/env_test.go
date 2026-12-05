package keys

import (
	"slices"
	"testing"
)

func TestStrippedEnvHasTheNineNamesIncludingCodex(t *testing.T) {
	got := StrippedEnv()
	if len(got) != 9 {
		t.Errorf("StrippedEnv has %d names, want 9: %v", len(got), got)
	}
	for _, name := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY", "CODEX_API_KEY", "CLAUDE_CODE_USE_BEDROCK"} {
		if !slices.Contains(got, name) {
			t.Errorf("%s is missing", name)
		}
	}
}
