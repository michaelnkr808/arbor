package keys

import (
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// StrippedEnv lists the environment variables Arbor removes before it runs
// another program: the AI key variables, the cloud switches that route Claude
// Code to another billing account, and CODEX_API_KEY, which overrides the
// Codex login. A caller filters its environment with this list so an API key
// is never passed on by accident.
func StrippedEnv() []string {
	return []string{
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
}

// ProgramStrippedEnv are the key variables of the program named program,
// removed from its own start on top of StrippedEnv (its row's
// programs.Launch.StripEnv).
func ProgramStrippedEnv(program string) []string {
	return programs.ByProgram(program).Launch().StripEnv
}

// AllKeyVariables are every key variable any start removes: StrippedEnv and
// every row's programs.Launch.StripEnv, sorted, each once.
func AllKeyVariables() []string {
	return slices.Clone(sharedKeyVariables())
}

func IsKeyVariable(name string) bool {
	_, found := slices.BinarySearch(sharedKeyVariables(), name)
	return found
}

var sharedKeyVariables = sync.OnceValue(func() []string {
	names := StrippedEnv()
	for _, k := range programs.All() {
		names = append(names, k.Launch().StripEnv...)
	}
	slices.Sort(names)
	return slices.Compact(names)
})

// Environ returns the current environment minus every StrippedEnv name, and
// minus any name for which extra returns true (extra may be nil). The result
// is never nil, so a program started with it as cmd.Env does not fall back to
// inheriting everything.
func Environ(extra func(name string) bool) []string {
	strip := StrippedEnv()
	env := []string{}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if slices.Contains(strip, name) || (extra != nil && extra(name)) {
			continue
		}
		env = append(env, kv)
	}
	return env
}

func WithoutTmux(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if name != "TMUX" && name != "TMUX_PANE" {
			out = append(out, kv)
		}
	}
	return out
}
