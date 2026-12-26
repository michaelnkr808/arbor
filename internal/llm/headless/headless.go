package headless

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/procgroup"
)

// ProviderName is the ID of this provider.
const ProviderName = "claudecode"

// DefaultModel is the model alias used when New is given an empty model.
const DefaultModel = "sonnet"

// ErrNotInstalled is returned by New when the claude program cannot be found.
var ErrNotInstalled = errors.New("the claude program was not found; install Claude Code first")

// Limits and timings. They are fields on Provider (set from these in New) so
// tests can shrink them.
const (
	defaultInitTimeout = 30 * time.Second // how long to wait for the init event
	defaultGrace       = 500 * time.Millisecond
	defaultMaxLine     = 16 << 20 // longest single line we keep, in bytes
	defaultMaxOutput   = 64 << 20 // most output we accept for one reply
	stderrKeep         = 8 << 10  // how much of stderr we remember
)

// Provider runs `claude -p` for each request. It implements llm.Provider.
type Provider struct {
	binary string
	model  string
	effort string

	initTimeout time.Duration // no init event within this is an error
	grace       time.Duration // SIGINT to SIGKILL delay on cancel
	maxLine     int
	maxOutput   int
}

// Compile-time check that *Provider satisfies the llm.Provider interface.
var _ llm.Provider = (*Provider)(nil)

// New makes a Provider that runs the given claude program (a name looked up on
// PATH, or a full path; empty means "claude"). model is an alias such as
// "haiku" or a full model name (DefaultModel if empty). effort is passed as
// --effort when not empty. No key is needed: Claude Code uses its own login.
func New(binary, model, effort string) (*Provider, error) {
	if binary == "" {
		binary = "claude"
	}
	if _, err := exec.LookPath(binary); err != nil {
		return nil, ErrNotInstalled
	}
	if model == "" {
		model = DefaultModel
	}
	return &Provider{
		binary:      binary,
		model:       model,
		effort:      effort,
		initTimeout: defaultInitTimeout,
		grace:       defaultGrace,
		maxLine:     defaultMaxLine,
		maxOutput:   defaultMaxOutput,
	}, nil
}

// Name returns "claudecode".
func (p *Provider) Name() string { return ProviderName }

// Model returns the model alias or name this provider passes to claude.
func (p *Provider) Model() string { return p.model }

// Stream starts a claude call; see llm.Provider.Stream.
func (p *Provider) Stream(ctx context.Context, req llm.Request) <-chan llm.Event {
	events := make(chan llm.Event, 16)
	// The goroutine sends events and closes the channel when it is done, so
	// the caller can write "for ev := range ch".
	go func() {
		defer close(events)
		p.run(ctx, req, events)
	}()
	return events
}

// run starts the process, reads its output, and sends the last event. It does
// not return until the process (and its group) is gone, so a closed channel
// means nothing of ours is left running.
func (p *Provider) run(ctx context.Context, req llm.Request, out chan<- llm.Event) {
	prompt, err := buildPrompt(req)
	if err != nil {
		emitError(ctx, out, err)
		return
	}
	cmd := exec.Command(p.binary, p.buildArgs(req)...)
	cmd.Env = envFor(req)
	procgroup.Own(cmd)
	stderr := &procgroup.TailBuffer{Max: stderrKeep}
	cmd.Stderr = stderr
	// io.Pipe is an in-memory pipe. Setting cmd.Stdout to its writer makes
	// the exec package copy the process output into it in a goroutine, which
	// cmd.Wait waits for (at most WaitDelay) even if a leftover child still
	// holds the real pipe open.
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	// The prompt goes in on stdin; strings.NewReader is an in-memory reader.
	cmd.Stdin = strings.NewReader(prompt)
	cmd.WaitDelay = time.Second
	endGroup, err := procgroup.Start(cmd)
	if err != nil {
		pw.Close()
		emitError(ctx, out, fmt.Errorf("could not start claude: %w", err))
		return
	}

	exited := make(chan struct{}) // closed once the process is reaped
	var waitErr error             // how the process ended (exit status), for error messages
	go func() {
		waitErr = cmd.Wait() // read only after <-exited, which orders it
		pw.Close()           // lets the reader see end-of-file
		endGroup()
		close(exited)
	}()

	// Cancel watcher: when ctx is cancelled, stop the process group.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			procgroup.Stop(cmd, exited, p.grace)
		case <-done:
		}
	}()

	t := &turn{ctx: ctx, out: out, oneShot: req.OneShot}
	var timedOut atomic.Bool
	timer := time.AfterFunc(p.initTimeout, func() {
		if !t.sawInit.Load() {
			timedOut.Store(true)
			procgroup.Kill(cmd)
		}
	})
	defer timer.Stop()

	fatal := p.readEvents(pr, t, func() { procgroup.Kill(cmd) })
	pr.Close() // unblocks the copier if we stopped reading early
	if fatal != nil {
		procgroup.Kill(cmd)
	}
	<-exited
	procgroup.Kill(cmd) // sweep up anything the process left behind

	p.report(ctx, out, t, fatal, timedOut.Load(), stderr, waitErr)
}

// report sends the single last event for the turn.
func (p *Provider) report(ctx context.Context, out chan<- llm.Event, t *turn, fatal error, timedOut bool, stderr *procgroup.TailBuffer, waitErr error) {
	switch {
	case errors.Is(fatal, errReaderGone):
		return
	case fatal != nil:
		emitError(ctx, out, fatal)
	case t.result != nil:
		// A complete result wins even if a cancel landed right after it.
		t.finish()
	case ctx.Err() != nil:
		emitError(ctx, out, ctx.Err())
	case timedOut:
		emitError(ctx, out, withStderr("Claude Code did not start in time", stderr))
	default:
		emitError(ctx, out, withStderr(endedMessage(waitErr), stderr))
	}
}

// readEvents reads lines until the stream ends, feeding each to the turn. It
// returns the first fatal error (nil on a normal end of stream). kill is
// called to stop a process that lingers after its result.
func (p *Provider) readEvents(r io.Reader, t *turn, kill func()) error {
	// A bufio.Reader reads in chunks and lets us split lines ourselves. Unlike
	// bufio.Scanner it has no hard line limit that stops the whole scan.
	br := bufio.NewReader(r)
	total := 0
	var lingerTimer *time.Timer
	for {
		line, tooLong, n, err := procgroup.ReadLine(br, p.maxLine)
		total += n
		if total > p.maxOutput {
			return errors.New("the reply was larger than Arbor accepts")
		}
		if len(line) > 0 && !tooLong {
			if herr := t.handle(line); herr != nil {
				return herr
			}
		}
		// After the result line the process should exit by itself. If it
		// does not within a few graces, stop it so the stream ends.
		if t.result != nil && lingerTimer == nil {
			lingerTimer = time.AfterFunc(4*p.grace, kill)
			defer lingerTimer.Stop() // inside the loop, but the "== nil" test makes it run once
		}
		if err != nil {
			return nil // io.EOF: the stream is over; the caller decides what that means
		}
	}
}

// endedMessage is the text for a stream that stopped without a result. The
// exit status (for example "exit status 1") helps tell "not logged in" from a
// crash.
func endedMessage(waitErr error) string {
	if waitErr != nil {
		return fmt.Sprintf("the reply ended unexpectedly (%v)", waitErr)
	}
	return "the reply ended unexpectedly"
}

// withStderr builds an error from msg plus the last lines claude wrote to
// stderr, when there are any.
func withStderr(msg string, stderr *procgroup.TailBuffer) error {
	if tail := stderr.LastLines(5); tail != "" {
		return fmt.Errorf("%s: %s", msg, tail)
	}
	return errors.New(msg)
}

// emitError sends an EventError carrying err.
func emitError(ctx context.Context, out chan<- llm.Event, err error) {
	llm.Emit(ctx, out, llm.Event{Kind: llm.EventError, Err: err})
}
