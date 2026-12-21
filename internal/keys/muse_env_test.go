package keys

import (
	"slices"
	"testing"
)

func TestMuseCodeLosesItsKeyVariables(t *testing.T) {
	got := ProgramStrippedEnv("muse")
	for _, name := range []string{"META_API_KEY", "LLAMA_API_KEY"} {
		if !slices.Contains(got, name) {
			t.Errorf("%s is kept: %v", name, got)
		}
	}
	if slices.Contains(ProgramStrippedEnv("grok"), "META_API_KEY") || slices.Contains(StrippedEnv(), "META_API_KEY") {
		t.Error("Muse Code's list leaks into other starts")
	}
}
