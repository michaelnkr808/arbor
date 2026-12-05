package keys

import (
	"slices"
	"strings"
)

// An agent fold's summary runs Claude Code or Codex as a child process on the owner's
// subscription, forking an agent's session. Such a child must not think it is
// part of the session it was started from, or of Claude Code's own plumbing.
// So on top of StrippedEnv (the key and billing variables) it gets a second
// strip list, kept apart so the plain list does not change for every other
// program Arbor starts.

// childStripPrefixes are the families of variables a child session never
// inherits: Claude Code's own session plumbing (CLAUDE_CODE_SESSION_ID,
// CLAUDE_CODE_MESSAGING_SOCKET and the like) and the Codex companion
// plugin's variables.
var childStripPrefixes = []string{"CLAUDE_CODE_", "CODEX_COMPANION_"}

// childStripNames are single variables a child never inherits.
var childStripNames = []string{
	"CLAUDECODE", "AI_AGENT",
	// What Claude Code exports to its children besides CLAUDE_CODE_*: the
	// session's own effort and pid, and the plugin and hook plumbing.
	"CLAUDE_EFFORT", "CLAUDE_PID", "CLAUDE_PLUGIN_DATA", "CLAUDE_PLUGIN_ROOT", "CLAUDE_PROJECT_DIR", "CLAUDE_ENV_FILE",
}

// childKeepNames are the CLAUDE_CODE_* variables that are user settings Claude
// Code documents, so a child keeps them. Everything else with the prefix goes.
// CLAUDE_CODE_USE_BEDROCK, _VERTEX and _FOUNDRY are not here and are also in
// StrippedEnv: they would move billing to another account.
var childKeepNames = []string{
	"CLAUDE_CODE_MAX_OUTPUT_TOKENS",
	"CLAUDE_CODE_OAUTH_TOKEN", // the subscription login itself (claude setup-token), same billing
}

// ChildStripNames are the single variables a child never inherits (not the
// families of childStripPrefixes), a copy.
func ChildStripNames() []string { return slices.Clone(childStripNames) }

// ChildStripPrefixes are the families of variables a child never inherits, a copy.
func ChildStripPrefixes() []string { return slices.Clone(childStripPrefixes) }

// ChildStripped reports whether a child session must not inherit the variable.
// It covers only the child list; Environ adds StrippedEnv on top.
func ChildStripped(name string) bool {
	if slices.Contains(childKeepNames, name) {
		return false
	}
	if slices.Contains(childStripNames, name) {
		return true
	}
	for _, p := range childStripPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// ChildEnviron is the environment for a child session: the current one minus
// StrippedEnv and minus the child list. It is never nil.
func ChildEnviron() []string { return Environ(ChildStripped) }
