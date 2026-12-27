package tmuxdesk

import (
	"context"
	"errors"
	"os/exec"
	"regexp"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// Whether the installed Claude Code knows --session-id, asked once per run.
//
// The idea in plain words: Arbor gives a new conversation its id itself
// (StartOptions.SessionID) only when claude says it can take one. Its help
// text is read once, off the UI thread, by the first start that would give
// an id, and the answer is kept for the rest of the run. A claude whose help
// does not list the flag, or whose help can't be read, starts without it,
// and the id comes from the next look at the agents, as it did before Arbor
// gave ids; one line in the daily log says so.

var sessionIDCheck struct {
	mu    sync.Mutex
	done  bool
	known bool
	note  string // the log line, until TakeSessionIDNote takes it
	help  []byte
}

// sessionIDHelp runs claude's help (a var so tests stand in for it).
var sessionIDHelp = readHelp

// helpWaitDelay is how long the help's read waits, once claude has exited
// (or its 15 s ran out), for its output to close: a claude that is a
// wrapper script may leave a child holding it open.
const helpWaitDelay = 2 * time.Second

// readHelp runs bin --help, at most 15 s, and returns what it printed. A
// wrapper that exited cleanly but left a child holding its output is read
// as it is after helpWaitDelay (exec.ErrWaitDelay is not a failure then).
func readHelp(ctx context.Context, bin string) ([]byte, error) {
	return readHelpOf(ctx, startKind(ProgramClaude), bin)
}

func readHelpOf(ctx context.Context, k programs.Kind, bin string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--help")
	cmd.Env = keyEnv(k.Launch())
	cmd.WaitDelay = helpWaitDelay
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() {
		err = nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		err = withSaid(err, string(exit.Stderr))
	}
	return out, err
}

// helpFlag is the --session-id line of claude's help.
var helpFlag = flagLine("--session-id")

func flagLine(flag string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^\s*(-\S+,\s*)?` + regexp.QuoteMeta(flag) + `\b`)
}

// KnowsSessionID reports whether the claude this desk starts lists
// --session-id in its help: read once per run, then the kept answer. It may
// take a moment the first time, so it is called only from a start's own
// command, never on the UI thread.
func (d *Desk) KnowsSessionID(ctx context.Context) bool {
	s := &sessionIDCheck
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return s.known
	}
	path, err := d.lookProgram(ProgramClaude)
	var out []byte
	if err == nil {
		out, err = sessionIDHelp(ctx, path)
	}
	if err != nil && ctx.Err() != nil {
		return false // this start was cancelled: ask again next time
	}
	s.done, s.known, s.help = true, err == nil && helpFlag.Match(out), out
	switch {
	case err != nil:
		s.note = "Arbor could not read Claude Code's help (" + common.CleanLine(err.Error(), 100) + "), so it starts new conversations without --session-id this run: their ids come from the agent list, as before"
	case !s.known:
		s.note = "Claude Code's help does not list --session-id, so Arbor starts new conversations without it this run: their ids come from the agent list, as before"
	}
	return s.known
}

var pluginDirFlag = flagLine("--plugin-dir")

func (d *Desk) knowsPluginDir(ctx context.Context) bool {
	d.KnowsSessionID(ctx)
	s := &sessionIDCheck
	s.mu.Lock()
	defer s.mu.Unlock()
	return pluginDirFlag.Match(s.help)
}

// TakeSessionIDNote is the daily log's line about the check, once: "" when
// claude knows the flag, when it was not asked yet, or after the first take.
func TakeSessionIDNote() string {
	s := &sessionIDCheck
	s.mu.Lock()
	defer s.mu.Unlock()
	note := s.note
	s.note = ""
	return note
}

// ResetSessionIDCheck forgets the kept answer (for tests).
func ResetSessionIDCheck() {
	s := &sessionIDCheck
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done, s.known, s.note, s.help = false, false, "", nil
}
