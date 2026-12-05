package common

import (
	"context"
	"errors"
	"os/exec"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm/codexp"
)

// ClaudeAvailable reports whether the claude program is on PATH. It is a
// variable (a function value) so tests can pretend either way without
// touching the real PATH.
var ClaudeAvailable = func() bool {
	_, err := exec.LookPath("claude")
	return err == nil
}

// CodexCheckTimeout is how long the Codex login check may take (a variable so
// a test can shorten it).
var CodexCheckTimeout = 3 * time.Second

// CodexMissingText is the reason shown when the codex program is not on PATH.
const CodexMissingText = "codex not found on PATH"

// CodexStatus checks Codex and returns "" when it is ready,
// otherwise a few words on why not. Like claudeAvailable it is a variable so
// tests can replace it. It runs `codex login status`, which takes well under a
// second, so it gets three seconds. It runs in a Cmd, never on the Update loop
// (see codexCheckCmd).
var CodexStatus = func() string {
	ctx, cancel := context.WithTimeout(context.Background(), CodexCheckTimeout)
	defer cancel()
	err := codexp.LoginStatus(ctx, "codex")
	switch {
	case err == nil:
		return ""
	case ctx.Err() != nil:
		return "the login check timed out"
	case errors.Is(err, codexp.ErrNotInstalled):
		return CodexMissingText
	case errors.Is(err, codexp.ErrAPIKeyLogin):
		return "logged in with an API key"
	}
	return "not logged in"
}

// NotReadyText says why a provider is not ready, in a few words, or "" when
// it is ready. Codex is not asked here: its check starts a program, so it runs
// in the background (see codexCheckCmd) and the Settings state remembers the
// answer.
func NotReadyText(providerID string) string {
	switch providerID {
	case keys.ClaudeCode:
		if !ClaudeAvailable() {
			return "claude not found on PATH"
		}
	}
	return ""
}
