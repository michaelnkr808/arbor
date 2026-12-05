package keys

import (
	"os"
	"slices"
	"strings"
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
