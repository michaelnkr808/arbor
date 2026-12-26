package keys

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestKeyVariablesAreStrippedEnvAndEveryProgramsOwnNames(t *testing.T) {
	want := StrippedEnv()
	for _, k := range programs.All() {
		want = append(want, ProgramStrippedEnv(k.Program)...)
	}
	slices.Sort(want)
	want = slices.Compact(want)
	if got := AllKeyVariables(); !slices.Equal(got, want) {
		t.Errorf("AllKeyVariables = %v, want %v", got, want)
	}
	for _, name := range want {
		if !IsKeyVariable(name) {
			t.Errorf("IsKeyVariable(%q) = false", name)
		}
	}
	for _, name := range []string{"", "PATH", "HOME", "OPENAI_API_KEY_", "openai_api_key"} {
		if IsKeyVariable(name) {
			t.Errorf("IsKeyVariable(%q) = true", name)
		}
	}
}

func TestIsKeyVariableDoesNotAllocate(t *testing.T) {
	IsKeyVariable("PATH")
	if n := testing.AllocsPerRun(100, func() {
		IsKeyVariable("PATH")
		IsKeyVariable("OPENAI_API_KEY")
	}); n != 0 {
		t.Errorf("IsKeyVariable allocates %v times, want none", n)
	}
}

func TestChangingTheListDoesNotChangeTheLookup(t *testing.T) {
	got := AllKeyVariables()
	first := got[0]
	got[0] = "CHANGED"
	if !IsKeyVariable(first) || IsKeyVariable("CHANGED") {
		t.Error("the list is shared")
	}
}
