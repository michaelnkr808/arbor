package claudecode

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

// keyVariables are removed from every child's environment so that Claude Code
// uses the owner's subscription login and never an API key or another provider.
//
// The list itself is shared: keys.StrippedEnv.
var keyVariables = keys.StrippedEnv()

// maxOutput is how much of a command's output is kept (the end of it).
const maxOutput = 4 << 20 // 4 MiB

// Client runs the claude program. Make one with New and change the fields
// before use if needed; tests point Bin at a fake script.
type Client struct {
	// Bin is the program to run: a name looked up on PATH, or a full path.
	Bin string
	// Timeout limits every call.
	Timeout time.Duration
}

// New returns a Client for the "claude" program on PATH.
func New() *Client {
	return &Client{
		Bin:     "claude",
		Timeout: 15 * time.Second,
	}
}

// Available reports whether the claude program can be found.
func (c *Client) Available() bool {
	_, err := exec.LookPath(c.Bin)
	return err == nil
}

// ErrNotInstalled is returned when the claude program cannot be found.
var ErrNotInstalled = errors.New("the claude program was not found; install Claude Code first")

// Error is a failed claude call. Text is what claude itself said (cleaned of
// terminal codes), so the user sees Claude's own explanation.
type Error struct {
	Op       string // the claude subcommand, such as "rm"
	Text     string // claude's output, may be empty
	TimedOut bool   // the call ran out of time
	Canceled bool   // the caller cancelled the context
	Cause    error  // the underlying Go error
}

// Error returns Claude's own words when it gave any.
func (e *Error) Error() string {
	switch {
	case e.Canceled:
		return fmt.Sprintf("claude %s was cancelled", e.Op)
	case e.TimedOut:
		return fmt.Sprintf("claude %s took too long", e.Op)
	case e.Text != "":
		return e.Text
	default:
		return fmt.Sprintf("claude %s failed: %v", e.Op, e.Cause)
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
	return env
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
	data    []byte
	max     int
	dropped bool // true once any bytes have been thrown away
}

// Write appends p and drops the oldest bytes if the buffer is over its limit.
func (b *tailBuffer) Write(p []byte) (int, error) {
	b.data = append(b.data, p...)
	if len(b.data) > b.max {
		b.data = b.data[len(b.data)-b.max:]
		b.dropped = true
	}
	return len(p), nil // always report everything as written
}

// run starts claude with args in dir and returns its standard output. When it
// fails, the returned *Error carries what claude printed. A context is used so
// the caller can cancel, and a timeout is added on top.
func (c *Client) run(ctx context.Context, timeout time.Duration, dir string, args ...string) (string, error) {
	op := "command"
	if len(args) > 0 {
		op = args[0]
	}
	if !c.Available() {
		return "", ErrNotInstalled
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel() // release the timer when we return

	cmd := exec.CommandContext(ctx, c.Bin, args...)
	cmd.Dir = dir
	cmd.Env = cleanEnv()
	cmd.WaitDelay = time.Second // do not wait forever on pipes a child still holds
	stdout := &tailBuffer{max: maxOutput}
	stderr := &tailBuffer{max: maxOutput}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	ownGroup(cmd)
	untrack, err := procgroup.Start(cmd)
	if err == nil {
		err = cmd.Wait()
		untrack()
	}
	if err == nil {
		return string(stdout.data), nil
	}
	// If claude exited successfully but a grandchild still held the output
	// pipe, Go reports exec.ErrWaitDelay. The output so far is returned with
	// the error so a caller that cares (Start) can treat it as success.
	return string(stdout.data), &Error{
		Op:       op,
		Text:     failureText(stdout.data, stderr.data),
		TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded),
		Canceled: errors.Is(ctx.Err(), context.Canceled),
		Cause:    err,
	}
}

// maxFailureLines is how many of the last lines of claude's output an error keeps.
const maxFailureLines = 8

// failureText joins whatever claude printed (stdout, a newline, stderr),
// cleans it, and keeps the last few lines.
func failureText(stdout, stderr []byte) string {
	// string(...) makes a new copy of each byte slice, so the buffers
	// themselves are never shared or changed here.
	both := string(stdout) + "\n" + string(stderr)
	return tailLines(tidyLines(stripEscapes(both)), maxFailureLines)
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
// (keeping newlines and tabs) so text from claude cannot move the cursor or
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
