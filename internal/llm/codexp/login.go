package codexp

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// ErrNotLoggedIn is returned (inside an EventError, or by LoginStatus) when
// Codex has no ChatGPT login. The words are meant to be shown to the owner.
var ErrNotLoggedIn = errors.New("Codex isn't logged in; run `codex login`")

// ErrAPIKeyLogin is returned when Codex is logged in with an API key instead
// of a ChatGPT plan. That would bill the API account, which Arbor's Codex
// provider is not for.
var ErrAPIKeyLogin = errors.New("Codex is logged in with an API key, which bills the API; run `codex login` and sign in with ChatGPT")

// loginTimeout bounds `codex login status`, which only reads a local file and
// normally takes a fraction of a second.
const loginTimeout = 15 * time.Second

// LoginStatus runs `codex login status` and reports whether Codex is logged
// in with a ChatGPT plan. It returns nil when it is, ErrNotInstalled when the
// program is missing, ErrNotLoggedIn when there is no login, and ErrAPIKeyLogin
// for an API-key login. The environment is cleaned first, so a stray
// CODEX_API_KEY cannot change the answer.
func LoginStatus(ctx context.Context, binary string) error {
	if binary == "" {
		binary = "codex"
	}
	if _, err := exec.LookPath(binary); err != nil {
		return ErrNotInstalled
	}
	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "login", "status")
	cmd.Env = cleanEnv()
	// Codex prints "Logged in using ChatGPT" on stderr, so read both streams.
	out, err := cmd.CombinedOutput()
	return judgeLogin(string(out), err)
}

// judgeLogin turns the output and exit status of `codex login status` into a
// result. It fails closed: only a clean exit whose text says "ChatGPT" counts
// as logged in. Anything else is refused, and the error carries the line Codex
// printed so the owner can see why.
func judgeLogin(output string, runErr error) error {
	text := strings.ToLower(output)
	line := firstLine(output)
	switch {
	case runErr == nil && strings.Contains(text, "chatgpt") && !strings.Contains(text, "api key"):
		return nil
	case strings.Contains(text, "api key"):
		return withCodexSaid(ErrAPIKeyLogin, line)
	}
	return withCodexSaid(ErrNotLoggedIn, line)
}

// withCodexSaid adds what Codex printed to err (nothing if it printed nothing).
// errors.Is still finds err inside the result.
func withCodexSaid(err error, line string) error {
	if line == "" {
		return err
	}
	return fmt.Errorf("%w (codex said: %q)", err, line)
}

// firstLine is the first non-empty line of s, trimmed and cut to 200 bytes.
func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			if len(l) > 200 {
				l = l[:200]
			}
			return l
		}
	}
	return ""
}
