package codexcli

import (
	"context"
	"errors"
	"strings"
)

// ReviewOptions says what to review. Exactly one of Base, Commit and
// Uncommitted must be set.
type ReviewOptions struct {
	// Dir is the repository folder (a worktree is fine).
	Dir string
	// Base reviews the changes against this branch (--base).
	Base string
	// Commit reviews the changes one commit introduced (--commit).
	Commit string
	// Uncommitted reviews staged, unstaged and untracked changes.
	Uncommitted bool
	// Prompt, when set, is custom review instructions (sent on standard
	// input). Codex may refuse to combine it with some targets.
	Prompt string
	// Model and Effort work as in ExecOptions.
	Model  string
	Effort string
	// Ephemeral keeps the review from leaving a saved session behind.
	Ephemeral bool
}

// reviewArgs builds the arguments after "codex" for a review. Plain
// "codex review" has no JSON mode, so "codex exec review --json" is used.
func reviewArgs(o ReviewOptions) ([]string, error) {
	targets := 0
	for _, set := range []bool{o.Base != "", o.Commit != "", o.Uncommitted} {
		if set {
			targets++
		}
	}
	if targets != 1 {
		return nil, errors.New("choose exactly one of Base, Commit and Uncommitted to review")
	}
	if err := checkOptional("model", o.Model); err != nil {
		return nil, err
	}
	if err := checkOptional("effort", o.Effort); err != nil {
		return nil, err
	}
	// "codex exec review" has no --sandbox flag, so the read-only sandbox is
	// pinned with -c: whatever sandbox_mode the owner's config.toml or a
	// profile says, an unattended review never gets write access, and never
	// stops to ask.
	args := []string{"exec", "review", "--json", "-c", `sandbox_mode="read-only"`, "-c", `approval_policy="never"`}
	args = append(args, commonFlags(o.Model, o.Effort, o.Ephemeral)...)
	switch {
	case o.Base != "":
		if !safeRef.MatchString(o.Base) {
			return nil, errors.New("base branch " + quote(o.Base) + " is not allowed")
		}
		args = append(args, "--base", o.Base)
	case o.Commit != "":
		if !hexSHA.MatchString(o.Commit) {
			return nil, errors.New("commit " + quote(o.Commit) + " is not a commit id")
		}
		args = append(args, "--commit", o.Commit)
	default:
		args = append(args, "--uncommitted")
	}
	if o.Prompt != "" {
		args = append(args, "-")
	}
	return args, nil
}

// quote wraps a value in quotes for a message.
func quote(s string) string { return `"` + s + `"` }

// Review runs "codex exec review --json" and returns the review text (the
// final agent message). A review leaves a saved session behind unless
// Ephemeral is set; ReviewFull also returns its id so the caller can Delete it.
func (c *Client) Review(ctx context.Context, o ReviewOptions) (string, error) {
	res, err := c.ReviewFull(ctx, o)
	return res.Text, err
}

// ReviewFull is Review with the whole Result (the thread id too).
func (c *Client) ReviewFull(ctx context.Context, o ReviewOptions) (Result, error) {
	args, err := reviewArgs(o)
	if err != nil {
		return Result{}, err
	}
	return c.runEvents(ctx, "exec review", o.Dir, args, o.Prompt)
}

// Delete permanently removes a saved session ("codex delete --force ID").
// It exists so a caller can clean up what a review or a test run left behind.
// Pass only ids this program created; never a listed or guessed id. It only
// ever acts on the id it is given, and the id is checked to be a plain word.
func (c *Client) Delete(ctx context.Context, threadID string) error {
	if err := checkWord("session id", threadID); err != nil {
		return err
	}
	out := c.run(ctx, c.QuickTimeout, call{op: "delete", args: []string{"delete", "--force", threadID}})
	if out.err != nil {
		return failure(out, nil)
	}
	return nil
}

// LoginStatus runs "codex login status". loggedIn is true when Codex exits
// with status 0 and does not say it is logged out. text is Codex's own line
// ("Logged in using ChatGPT"), for display. A Codex that runs but says it is
// not logged in is not an error; err is for a missing program, a timeout or a
// cancel.
func (c *Client) LoginStatus(ctx context.Context) (loggedIn bool, text string, err error) {
	out := c.run(ctx, c.QuickTimeout, call{op: "login status", args: []string{"login", "status"}})
	text = cleanStatus(out.stdout, out.stderr)
	if out.err == nil {
		return !strings.Contains(strings.ToLower(text), "not logged in"), text, nil
	}
	var e *Error
	if errors.As(out.err, &e) && !e.TimedOut && !e.Canceled && isExitError(e.Cause) {
		return false, text, nil // it ran and said no
	}
	return false, text, out.err
}

// cleanStatus joins what a status call printed into one clean block.
func cleanStatus(stdout []byte, stderr string) string {
	text := strings.TrimSpace(stripEscapes(string(stdout)))
	if text == "" {
		text = stderr
	}
	return text
}
