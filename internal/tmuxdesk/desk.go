package tmuxdesk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/keys"
)

// keyVariables are removed from every child's environment, and from the
// environment of the agent that Start creates (unless its row keeps the
// person's keys, programs.Launch.KeepsKeys), so that Claude Code uses the
// owner's subscription login and never an API key or another provider. It is
// the same list as internal/claudecode. CLAUDE_CODE_OAUTH_TOKEN (the
// subscription's own token) is deliberately kept.
//
// The list itself is shared: keys.StrippedEnv.
var keyVariables = keys.StrippedEnv()

// Desk runs the tmux program. Make one with New and change the fields before
// use if needed; tests point TmuxBin and ClaudeBin at fake scripts and
// replace Getenv and ParentPID.
type Desk struct {
	mu     sync.Mutex                 // guards the caches below: the poll goroutine and Update both use them
	prefix prefixCache                // the tmux prefix key, for naming keys (prefix.go)
	focus  focusCache                 // the key that moves focus back to Arbor's list (focus.go)
	look   atomic.Pointer[BorderLook] // the border colours, nil until set (sidebar_style.go)
	// restoreMu is held by RestoreRecorded for its whole run and by the sweep
	// around each check and kill (sweep.go), so the two never interleave: a
	// leftover shell a restore has proved is never closed under it.
	restoreMu sync.Mutex
	// TmuxBin is the tmux program (a name looked up on PATH, or a path).
	TmuxBin string
	// ClaudeBin is the claude program that Start runs inside the new session.
	ClaudeBin string
	// CodexBin is the codex program that Start runs for ProgramCodex.
	CodexBin          string
	OpenCodeBin       string
	OpenCodeConfigDir string
	runProgram        programRun
	// ReportExe and ReportHome, when both are set, are Arbor's own program
	// and home: every agent of a program that reports its conversation
	// (programs.ConversationReported) is started with ReportCommand, unless
	// the person has that setting of their own (report.go). main sets them.
	ReportExe, ReportHome string
	// reports are the reports this Desk's starts gave, by pane and process
	// (ReportOf), guarded by reportsMu.
	reportsMu  sync.Mutex
	reports    map[string]Report
	screens    screenMemory
	quietTurns paneTurns
	ScreenTime time.Duration
	// Socket, when not empty, is a tmux socket name passed as "-L socket" to
	// every call, so a test can talk to its own private tmux server instead of
	// the owner's. Leave it empty in the app.
	Socket string
	// Timeout limits every call except Start.
	Timeout time.Duration
	// StartTimeout limits Start (several tmux calls in a row).
	StartTimeout time.Duration
	// SettleDelay is how long SendFirstMessage waits before it first looks at
	// a new Codex pane, so Codex has time to draw its screen.
	SettleDelay time.Duration
	// PollEvery is how often SendFirstMessage looks at the pane again.
	PollEvery time.Duration
	// EnterDelay is the pause between typing text and pressing Enter in
	// SendText. Codex treats characters that arrive in a quick burst as a
	// paste, and an Enter inside that burst becomes a new line instead of
	// sending the message (seen on a real Codex), so Enter has to wait.
	EnterDelay time.Duration
	// Getenv reads an environment variable. It is os.Getenv except in tests.
	Getenv func(string) string
	// ReadProcessTable returns a snapshot of the whole process table as a map
	// from pid to parent pid. It is one `ps` call except in tests, which fake
	// a chain of processes. Callers use the ParentTable method.
	ReadProcessTable func(ctx context.Context) (map[int]int, error)
	// ReadArgs returns the command line of each of the given processes (pid to
	// the program and its arguments, space separated). One `ps` call except in
	// tests. Callers use the ProcessArgs method.
	ReadArgs func(ctx context.Context, pids []int) (map[int]string, error)
	// ReadJob returns a process's process group, its terminal's foreground
	// process group and its terminal (Job). One `ps` call except in tests.
	ReadJob   func(ctx context.Context, pid int) (Job, error)
	ReadStart claudecode.ProcStartFunc

	Parking        Parking
	ReadForeground func(ctx context.Context, pids []int) (map[int]int, error)
	ReadArgv       func(pid int) ([]string, error)
	// ReadOnly refuses every tmux command that is not a read (see
	// ReadingCommand) before it runs. `arbor report` sets it, so a report can
	// never change the tmux server it looks at. A read-only Desk also runs
	// tmux with -u, so its output is UTF-8 in any locale (see tmux).
	ReadOnly bool
	// signal sends a signal to one process (syscall.Kill when nil), and
	// stopWait is how long a stop of an agent below a wrapper shell waits for
	// it to end (wrappedStopWait when 0). Tests set them (stop.go).
	signal    func(pid int, sig syscall.Signal) error
	stopWait  time.Duration
	quitShow  time.Duration
	quitEnd   time.Duration
	quitRetry time.Duration
}

// ErrReadOnly is what a refused command returns on a read-only Desk.
var ErrReadOnly = errors.New("tmux command refused: this Arbor only reads")

// ReadingCommand reports whether a tmux command (its arguments, the verb
// first) only reads: list-*, capture-pane with -p (without it the capture
// goes into a paste buffer), has-session, show-options, and display-message
// with -p (without -p it shows a message on a client). An argument that is
// ";" or ends in an unescaped ";" is refused whatever the verb: tmux reads it
// as the end of this command, and what follows as another one.
func ReadingCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	for _, a := range args {
		if strings.HasSuffix(a, ";") && !strings.HasSuffix(a, `\;`) {
			return false
		}
	}
	switch verb := args[0]; verb {
	case "has-session", "show-options":
		return true
	case "capture-pane", "display-message":
		return slices.Contains(args[1:], "-p")
	default:
		return strings.HasPrefix(verb, "list-")
	}
}

// New returns a Desk that runs the real tmux and claude with sensible limits.
func New() *Desk {
	d := &Desk{
		TmuxBin:      "tmux",
		ClaudeBin:    "claude",
		CodexBin:     "codex",
		OpenCodeBin:  "opencode",
		Timeout:      10 * time.Second,
		StartTimeout: 20 * time.Second,
		SettleDelay:  time.Second,
		PollEvery:    300 * time.Millisecond,
		EnterDelay:   600 * time.Millisecond,
		Getenv:       os.Getenv,
	}
	d.ReadProcessTable = d.psParentTable
	d.ReadArgs = d.psArgs
	d.ReadJob = d.psJob
	d.ReadStart = claudecode.PSStart
	d.ReadForeground = d.psForeground
	d.ReadArgv = readArgv
	return d
}

// Available reports whether the tmux program can be found.
func (d *Desk) Available() bool {
	_, err := exec.LookPath(d.TmuxBin)
	return err == nil
}

// InTmux reports whether Arbor itself runs inside a tmux session. tmux sets
// the TMUX variable for every program started in one of its panes.
func (d *Desk) InTmux() bool {
	return d.Getenv("TMUX") != ""
}

// ErrNotInstalled means the tmux program was not found.
var ErrNotInstalled = errors.New("tmux is not installed")

// Error is what a failed tmux call returns. Text is what tmux printed.
type Error struct {
	Op       string // the tmux subcommand, such as "list-panes"
	Text     string // what tmux printed on standard error, trimmed; may be empty
	TimedOut bool
	Cause    error
}

// Error describes the failure in one line.
func (e *Error) Error() string {
	switch {
	case e.TimedOut:
		return fmt.Sprintf("tmux %s timed out", e.Op)
	case e.Text != "":
		return fmt.Sprintf("tmux %s: %s", e.Op, e.Text)
	default:
		return fmt.Sprintf("tmux %s failed: %v", e.Op, e.Cause)
	}
}

// Unwrap lets errors.Is and errors.As see the underlying error.
func (e *Error) Unwrap() error { return e.Cause }

type stopped struct {
	run error
	ctx error
}

func (s stopped) Error() string   { return s.run.Error() }
func (s stopped) Unwrap() []error { return []error{s.run, s.ctx} }

func endedBy(ctx context.Context, runErr error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return stopped{run: runErr, ctx: ctxErr}
	}
	return runErr
}

func callError(ctx context.Context, op string, stderr *bytes.Buffer, runErr error) *Error {
	return &Error{
		Op:       op,
		Text:     strings.TrimSpace(stderr.String()),
		TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded),
		Cause:    endedBy(ctx, runErr),
	}
}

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

// withSocket puts "-L socket" in front of the tmux arguments when a private
// socket is set.
func (d *Desk) withSocket(args []string) []string {
	if d.Socket == "" {
		return args
	}
	return append([]string{"-L", d.Socket}, args...)
}

// tmux runs one tmux command and returns its standard output. The context is
// how the caller cancels; a timeout is added on top.
func (d *Desk) tmux(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	if !d.Available() {
		return "", ErrNotInstalled
	}
	if d.ReadOnly && !ReadingCommand(args) {
		return "", ErrReadOnly
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel() // release the timer when we return

	// -u: tmux output is UTF-8 whatever the locale. A client that thinks the
	// terminal is not UTF-8 (LANG and LC_* empty or "C", as in a plain ssh
	// session, a container, or a desk started by a service) turns tabs and
	// non-ASCII characters into "_", which breaks every tab-separated -F
	// format (the pane id and pid of a started agent) and every name with an
	// accent.
	full := append([]string{"-u"}, args...)
	cmd := exec.CommandContext(ctx, d.TmuxBin, d.withSocket(full)...)
	cmd.Env = cleanEnv()
	cmd.WaitDelay = time.Second // do not wait forever on pipes a child still holds
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err == nil {
		return stdout.String(), nil
	}
	return stdout.String(), callError(ctx, args[0], &stderr, err)
}

// exitCode returns the exit status of a failed command, or -1 when the
// failure was something else (the program missing, a timeout).
func exitCode(err error) int {
	var exitErr *exec.ExitError
	// errors.As walks the chain of wrapped errors looking for one of this type.
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

// noServer is true when tmux failed only because no tmux server is running,
// which for a listing simply means "nothing to list".
func noServer(err error) bool {
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	// A missing socket file also means no server; other connection errors
	// (permission denied, for example) are real problems and are not hidden.
	return strings.Contains(e.Text, "no server running") ||
		(strings.Contains(e.Text, "error connecting to") && strings.Contains(e.Text, "No such file or directory"))
}
