package claudecode

import (
	"slices"
	"testing"
)

// TestKeyVariablesAreTheNineNames checks the strip list against the nine names
// written out in full, so shrinking the shared list by mistake fails here too.
func TestKeyVariablesAreTheNineNames(t *testing.T) {
	want := []string{
		"ANTHROPIC_API_KEY",
		"ANTHROPIC_AUTH_TOKEN",
		"OPENAI_API_KEY",
		"GEMINI_API_KEY",
		"GOOGLE_API_KEY",
		"CODEX_API_KEY",
		"CLAUDE_CODE_USE_BEDROCK",
		"CLAUDE_CODE_USE_VERTEX",
		"CLAUDE_CODE_USE_FOUNDRY",
	}
	got := slices.Clone(keyVariables)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("keyVariables = %v, want %v", got, want)
	}
}
