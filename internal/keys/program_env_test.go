package keys

import (
	"slices"
	"testing"
)

func TestGrokBuildsKeyVariablesAreStrippedFromItsStartOnly(t *testing.T) {
	got := ProgramStrippedEnv("grok")
	for _, name := range []string{"XAI_API_KEY", "GROK_CODE_XAI_API_KEY", "CURSOR_API_KEY"} {
		if !slices.Contains(got, name) {
			t.Errorf("%s is not stripped: %v", name, got)
		}
	}
	got[0] = "CHANGED"
	if ProgramStrippedEnv("grok")[0] == "CHANGED" {
		t.Error("the list is shared")
	}
	for _, program := range []string{"claude", "codex", "opencode", ""} {
		if extra := ProgramStrippedEnv(program); len(extra) != 0 {
			t.Errorf("%q strips %v", program, extra)
		}
	}
	for _, name := range ProgramStrippedEnv("grok") {
		if slices.Contains(StrippedEnv(), name) {
			t.Errorf("%s is on both lists", name)
		}
	}
}
