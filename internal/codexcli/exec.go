package codexcli

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ExecOptions describes one headless turn.
type ExecOptions struct {
	// Dir is the folder Codex works in. Empty means Arbor's own folder.
	Dir string
	// Model, when set, is passed as -m.
	Model string
	// Effort, when set, is passed as -c model_reasoning_effort=<Effort>
	// (Codex has no flag for it).
	Effort string
	// Prompt is the message. Required; it is sent on standard input.
	Prompt string
	// Resume, when set, continues that thread (a session id). Codex keeps the
	// thread's history and the same id.
	Resume string
	// Fork, when set, starts a new thread that begins as a copy of that one.
	// Resume and Fork cannot both be set.
	Fork string
	// Ephemeral runs without saving the session, so it cannot be resumed.
	Ephemeral bool
	// Sandbox, when set, is passed as --sandbox: "read-only" is how a turn
	// that must change nothing is run. Only the three Codex names are allowed.
	Sandbox string
	// SkipGitCheck passes --skip-git-repo-check, for a turn run in a folder
	// that is not a repository (an empty scratch folder).
	SkipGitCheck bool
	// DisableShell passes --disable shell_tool: Codex gets no shell tool for
	// the turn, so it can only answer from the prompt. (Codex's own file
	// tools may remain; see the callers' notes.)
	DisableShell bool
}

// Result is what a finished headless call returned.
type Result struct {
	// Text is the final message: the last agent message in the events.
	Text string
	// ThreadID names the session. Pass it as Resume or Fork to continue.
	ThreadID string
	// Events is how many JSON event lines Codex printed.
	Events int
}

// execArgs builds the arguments after "codex" for a turn. The prompt is not
// among them: the last word is "-", which tells Codex to read the prompt from
// standard input. "--last" is never used; a session is always named by id.
func execArgs(o ExecOptions) ([]string, error) {
	if o.Prompt == "" {
		return nil, errors.New("no prompt given")
	}
	if o.Resume != "" && o.Fork != "" {
		return nil, errors.New("Resume and Fork cannot both be set")
	}
	if err := checkOptional("model", o.Model); err != nil {
		return nil, err
	}
	if err := checkOptional("effort", o.Effort); err != nil {
		return nil, err
	}
	args := []string{"exec"}
	id := ""
	switch {
	case o.Resume != "":
		args = append(args, "resume")
		id = o.Resume
	case o.Fork != "":
		args = append(args, "fork")
		id = o.Fork
	}
	if id != "" {
		if err := checkWord("session id", id); err != nil {
			return nil, err
		}
	}
	args = append(args, "--json")
	args = append(args, commonFlags(o.Model, o.Effort, o.Ephemeral)...)
	switch o.Sandbox {
	case "":
	case "read-only", "workspace-write", "danger-full-access":
		args = append(args, "--sandbox", o.Sandbox)
	default:
		return nil, errors.New("sandbox " + quote(o.Sandbox) + " is not allowed")
	}
	if o.SkipGitCheck {
		args = append(args, "--skip-git-repo-check")
	}
	if o.DisableShell {
		args = append(args, "--disable", "shell_tool")
	}
	if id != "" {
		args = append(args, id)
	}
	return append(args, "-"), nil
}

// checkOptional checks a value that may be empty.
func checkOptional(what, v string) error {
	if v == "" {
		return nil
	}
	return checkWord(what, v)
}

// commonFlags are the flags a turn and a review share.
func commonFlags(model, effort string, ephemeral bool) []string {
	var args []string
	if ephemeral {
		args = append(args, "--ephemeral")
	}
	if model != "" {
		args = append(args, "-m", model)
	}
	if effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+effort)
	}
	return args
}

// Exec runs one headless turn: "codex exec --json" with the prompt on
// standard input, or "exec resume ID" / "exec fork ID" to continue or branch a
// thread. It waits for Codex to finish and returns the final message and the
// thread id. Codex does not stream text in this mode; the reply arrives whole.
func (c *Client) Exec(ctx context.Context, o ExecOptions) (Result, error) {
	args, err := execArgs(o)
	if err != nil {
		return Result{}, err
	}
	return c.runEvents(ctx, "exec", o.Dir, args, o.Prompt)
}

// runEvents runs a call whose output is JSON events and reads the result.
func (c *Client) runEvents(ctx context.Context, op, dir string, args []string, prompt string) (Result, error) {
	log := &eventLog{}
	out := c.run(ctx, c.Timeout, call{op: op, dir: dir, args: args, stdin: prompt, stdout: log})
	log.flush()
	res := Result{Text: log.text, ThreadID: log.threadID, Events: log.events}
	if out.err != nil {
		return res, failure(out, log)
	}
	if log.failed {
		msg := log.message()
		if msg == "" {
			msg = "codex " + op + " failed"
		}
		return res, &Error{Op: op, Text: msg, Cause: errors.New("turn failed")}
	}
	if strings.TrimSpace(res.Text) == "" {
		text := out.stderr
		if text == "" {
			text = fmt.Sprintf("codex %s finished without a reply", op)
		}
		return res, &Error{Op: op, Text: text, Cause: errors.New("no agent message")}
	}
	return res, nil
}
