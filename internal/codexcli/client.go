// Package codexcli runs the Codex CLI (the "codex" program) as a child process
// and turns its output into small Go values. It imports no other Arbor
// package.
//
// A second package, internal/llm/codexp, also runs the codex program: it is
// the llm.Provider for summaries and turns and imports only package llm, so it
// keeps its own argument building and environment stripping. This package
// serves the outside check, reviews and the usage read.
//
// The idea in plain words: Codex is OpenAI's coding agent, and it can run on
// the owner's ChatGPT subscription. Arbor drives it the way it drives Claude
// Code (see internal/claudecode): start the real program, hand it the prompt,
// read what it prints. Three jobs are covered: check the login, run one
// headless turn (new, resumed or forked), and review a branch.
//
// # Safety rules built into the package
//
//   - Every child gets an environment without ANTHROPIC_API_KEY,
//     ANTHROPIC_AUTH_TOKEN, OPENAI_API_KEY, GEMINI_API_KEY, GOOGLE_API_KEY and
//     CODEX_API_KEY. CODEX_API_KEY is the one that matters: Codex prefers it
//     over the subscription login, so a stray key would silently bill the API.
//   - The prompt goes to Codex on standard input (never on the command line,
//     where "ps" would show it).
//   - "--last" is never passed. It would pick the newest session on the
//     machine, which may be the owner's, not Arbor's. A session is always
//     named by its id.
//   - The dangerous "bypass approvals and sandbox" flag is never passed.
//   - Every call has a time limit, the output kept is capped, and a failure
//     carries the end of what Codex said on its error output.
package codexcli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/procgroup"
)

// keyVariables are removed from every child's environment so that Codex uses
// the owner's subscription login and never an API key or another provider.
//
// The list itself is shared: keys.StrippedEnv.
var keyVariables = keys.StrippedEnv()

// maxOutput is how much of a command's error output is kept (the end of it).
const maxOutput = 1 << 20 // 1 MiB

// Client runs the codex program. Make one with New and change the fields
// before use if needed; tests point Bin at a fake script.
type Client struct {
	// Bin is the program to run: a name looked up on PATH, or a full path.
	Bin string
	// Timeout limits Exec and Review, which run a model.
	Timeout time.Duration
	// QuickTimeout limits the small calls: login status and delete.
	QuickTimeout time.Duration
	// ModelsTimeout limits each read of the model list (the refreshed one,
	// then the bundled one); 0 means 5 seconds.
	ModelsTimeout time.Duration
}

// New returns a Client for the "codex" program on PATH.
func New() *Client {
	return &Client{Bin: "codex", Timeout: 10 * time.Minute, QuickTimeout: 20 * time.Second}
}

// Available reports whether the codex program can be found.
func (c *Client) Available() bool {
	_, err := exec.LookPath(c.Bin)
	return err == nil
}

// ErrNotInstalled is returned when the codex program cannot be found.
var ErrNotInstalled = errors.New("the codex program was not found; install the Codex CLI first")

// Error is a failed codex call. Text is what Codex itself said (cleaned of
// terminal codes), so the user sees Codex's own explanation.
type Error struct {
	Op       string // the codex subcommand, such as "exec"
	Text     string // codex's words, may be empty
	TimedOut bool   // the call ran out of time
	Canceled bool   // the caller cancelled the context
	Cause    error  // the underlying Go error
}

// Error returns Codex's own words when it gave any.
func (e *Error) Error() string {
	switch {
	case e.Canceled:
		return fmt.Sprintf("codex %s was cancelled", e.Op)
	case e.TimedOut:
		return fmt.Sprintf("codex %s took too long", e.Op)
	case e.Text != "":
		return e.Text
	default:
		return fmt.Sprintf("codex %s failed: %v", e.Op, e.Cause)
	}
}

// Unwrap lets errors.Is and errors.As see the underlying error.
func (e *Error) Unwrap() error { return e.Cause }

// cleanEnv returns the current environment minus the key variables.
func cleanEnv() []string {
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if !isKeyVariable(kv) {
			env = append(env, kv)
		}
	}
	return keys.WithoutTmux(env)
}

// isKeyVariable is true for a "NAME=value" entry whose name is a key variable.
func isKeyVariable(kv string) bool {
	name, _, _ := strings.Cut(kv, "=")
	for _, key := range keyVariables {
		if name == key {
			return true
		}
	}
	return false
}

// tailBuffer is a Writer that keeps only the last max bytes written to it.
// A command that prints far too much cannot use up memory.
type tailBuffer struct {
	data []byte
	max  int
}

// Write appends p and drops the oldest bytes if the buffer is over its limit.
func (b *tailBuffer) Write(p []byte) (int, error) {
	b.data = append(b.data, p...)
	if len(b.data) > b.max {
		b.data = b.data[len(b.data)-b.max:]
	}
	return len(p), nil // always report everything as written
}

// call describes one run of codex.
type call struct {
	op     string    // the subcommand, for messages
	dir    string    // working folder; "" means Arbor's own
	args   []string  // everything after the program name
	stdin  string    // the prompt, or ""
	stdout *eventLog // where standard output goes; nil to ignore it
}

// outcome is what a finished call left behind.
type outcome struct {
	stdout []byte // kept only for calls with no event log
	stderr string // the end of the error output, cleaned
	err    error  // nil when codex exited with status 0
}

// run starts codex and waits for it. When stdout is nil, the output is kept
// (capped) in outcome.stdout. A context is used so the caller can cancel, and
// the timeout is added on top.
func (c *Client) run(ctx context.Context, timeout time.Duration, k call) outcome {
	if !c.Available() {
		return outcome{err: ErrNotInstalled}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel() // release the timer when we return

	cmd := exec.CommandContext(ctx, c.Bin, k.args...)
	cmd.Dir = k.dir
	cmd.Env = cleanEnv()
	cmd.WaitDelay = time.Second // do not wait forever on pipes a child still holds
	cmd.Stdin = strings.NewReader(k.stdin)
	plain := &tailBuffer{max: maxOutput}
	if k.stdout != nil {
		cmd.Stdout = k.stdout
	} else {
		cmd.Stdout = plain
	}
	stderr := &tailBuffer{max: maxOutput}
	cmd.Stderr = stderr

	ownGroup(cmd)
	untrack, err := procgroup.Start(cmd)
	if err == nil {
		err = cmd.Wait()
		untrack()
	}
	out := outcome{stdout: plain.data, stderr: cleanStderr(stderr.data)}
	if err != nil {
		out.err = &Error{
			Op:       k.op,
			TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded),
			Canceled: errors.Is(ctx.Err(), context.Canceled),
			Cause:    err,
		}
	}
	return out
}

// maxFailureLines is how many of the last lines of codex's error output an
// error keeps.
const maxFailureLines = 8

// stdinNotice is a line Codex prints even when it was given a prompt; it says
// nothing useful, so it is left out of error text.
const stdinNotice = "Reading additional input from stdin"

// cleanStderr cleans what codex printed on its error output and keeps the
// last few useful lines.
func cleanStderr(raw []byte) string {
	var lines []string
	for _, line := range strings.Split(stripEscapes(string(raw)), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, stdinNotice) {
			lines = append(lines, line)
		}
	}
	if len(lines) > maxFailureLines {
		lines = lines[len(lines)-maxFailureLines:]
	}
	return strings.Join(lines, "\n")
}

// Patterns for terminal escape codes. The order matters in stripEscapes.
var (
	oscCode = regexp.MustCompile(`\x1b\][^\x07\x1b]*(\x07|\x1b\\)`)
	// CSI: ESC [ then parameter bytes 0x30-0x3F ("0-?"), intermediate bytes
	// 0x20-0x2F (" -/") and one final byte 0x40-0x7E ("@-~").
	csiCode   = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	otherCode = regexp.MustCompile(`\x1b[()][0-9A-Za-z]|\x1b[@-Z\\-_0-9=>]`)
)

// stripEscapes removes terminal escape codes and other control characters
// (keeping newlines and tabs) so text from codex cannot move the cursor or
// change colours in Arbor's own screen.
func stripEscapes(s string) string {
	s = oscCode.ReplaceAllString(s, "")
	s = csiCode.ReplaceAllString(s, "")
	s = otherCode.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return -1
		}
		return r
	}, s)
}

// failure turns a finished call into the error a caller sees. The message
// Codex gave in its events comes first (it is the best explanation), then the
// end of its error output.
func failure(out outcome, log *eventLog) error {
	var e *Error
	if !errors.As(out.err, &e) {
		return out.err // not installed
	}
	e.Text = out.stderr
	if log != nil && log.message() != "" {
		e.Text = log.message()
	}
	return e
}

// safeWord is a value for a model, effort or session id: letters, digits, dot,
// underscore and dash, not starting with a dash (so it cannot be a flag).
var safeWord = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// safeRef is a git branch or ref name for --base: like safeWord but also
// allowing "/" and "@" (origin/main, feature/x).
var safeRef = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/@-]*$`)

// hexSHA is a commit id for --commit.
var hexSHA = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)

// checkWord refuses a value that is not a plain word.
func checkWord(what, v string) error {
	if !safeWord.MatchString(v) {
		return fmt.Errorf("%s %q is not allowed", what, v)
	}
	return nil
}

// isExitError reports whether err is codex exiting with a non-zero status
// (it ran, and said no), as opposed to failing to start or being killed.
func isExitError(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit)
}
