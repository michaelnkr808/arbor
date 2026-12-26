package codexp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/procgroup"
)

// ProviderName is the ID of this provider.
const ProviderName = "codex"

// DefaultModel is the model used when New is given an empty model. The Codex
// model list calls gpt-6-luna "fast and affordable", it answered every chat
// check on a ChatGPT plan, and it is the cheapest of the listed models.
const DefaultModel = "gpt-6-luna"

// ErrNotInstalled is returned by New when the codex program cannot be found.
var ErrNotInstalled = errors.New("the codex program was not found; install the Codex CLI first")

// Limits and timings. They are fields on Provider (set from these in New) so
// tests can shrink them.
const (
	defaultStartTimeout = 60 * time.Second // how long to wait for thread.started
	defaultGrace        = 500 * time.Millisecond
	defaultMaxLine      = 16 << 20 // longest single line we keep, in bytes
	defaultMaxOutput    = 64 << 20 // most output we accept for one reply
	stderrKeep          = 8 << 10  // how much of stderr we remember
)

// Provider runs `codex exec` for each request. It implements llm.Provider.
type Provider struct {
	binary string
	model  string
	effort string

	startTimeout time.Duration // no thread.started within this is an error
	grace        time.Duration // SIGINT to SIGKILL delay on cancel
	maxLine      int
	maxOutput    int
}

// loginOK remembers which codex programs passed the login check in this run
// (keyed by the program, since a test or a user may name another one). It is
// shared by every Provider, so rebuilding a Provider each turn does not
// re-run the check. A failed check is not remembered, so logging in and
// trying again works.
var (
	loginMu sync.Mutex
	loginOK = map[string]bool{}
)

// Compile-time check that *Provider satisfies the llm.Provider interface.
var _ llm.Provider = (*Provider)(nil)

// New makes a Provider that runs the given codex program (a name looked up on
// PATH, or a full path; empty means "codex"). model is a Codex model name
// (DefaultModel if empty). effort is sent as model_reasoning_effort when not
// empty. No key is needed: Codex uses its own ChatGPT login.
func New(binary, model, effort string) (*Provider, error) {
	if binary == "" {
		binary = "codex"
	}
	if _, err := exec.LookPath(binary); err != nil {
		return nil, ErrNotInstalled
	}
	if model == "" {
		model = DefaultModel
	}
	return &Provider{
		binary:       binary,
		model:        model,
		effort:       effort,
		startTimeout: defaultStartTimeout,
		grace:        defaultGrace,
		maxLine:      defaultMaxLine,
		maxOutput:    defaultMaxOutput,
	}, nil
}

// Name returns "codex".
func (p *Provider) Name() string { return ProviderName }

// Model returns the model name this provider passes to codex.
func (p *Provider) Model() string { return p.model }

// Stream starts a codex call; see llm.Provider.Stream. Codex does not stream
// text in this mode, so the reply arrives as one EventText just before
// EventDone.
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

// checkLogin runs the login check unless one already succeeded in this run
// for the same codex program.
func (p *Provider) checkLogin(ctx context.Context) error {
	loginMu.Lock()
	defer loginMu.Unlock()
	if loginOK[p.binary] {
		return nil
	}
	if err := LoginStatus(ctx, p.binary); err != nil {
		return err
	}
	loginOK[p.binary] = true
	return nil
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
	if err := p.checkLogin(ctx); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err() // a cancel during the check is not "not logged in"
		}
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
	cmd.Stdin = strings.NewReader(prompt)
	cmd.WaitDelay = time.Second
	endGroup, err := procgroup.Start(cmd)
	if err != nil {
		pw.Close()
		emitError(ctx, out, fmt.Errorf("could not start codex: %w", err))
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

	t := &turn{}
	var timedOut atomic.Bool
	var started atomic.Bool // set by the reader once the thread has started
	timer := time.AfterFunc(p.startTimeout, func() {
		if !started.Load() {
			timedOut.Store(true)
			procgroup.Kill(cmd)
		}
	})
	defer timer.Stop()

	fatal := p.readEvents(pr, t, &started, func() { procgroup.Kill(cmd) })
	pr.Close() // unblocks the copier if we stopped reading early
	if fatal != nil {
		procgroup.Kill(cmd)
	}
	<-exited
	procgroup.Kill(cmd) // sweep up anything the process left behind

	p.report(ctx, out, req, t, fatal, timedOut.Load(), stderr, waitErr)
}

// report sends the events that end the turn: the text and Done on success, an
// error otherwise.
func (p *Provider) report(ctx context.Context, out chan<- llm.Event, req llm.Request, t *turn, fatal error, timedOut bool, stderr *procgroup.TailBuffer, waitErr error) {
	switch {
	case fatal != nil:
		emitError(ctx, out, fatal)
	case t.completed && t.failure == "" && t.skippedLong:
		emitError(ctx, out, errors.New("Codex sent a line larger than Arbor accepts, so the reply may be missing"))
	case t.completed && t.failure == "" && t.hasText:
		// A complete turn wins even if a cancel landed right after it.
		if llm.Emit(ctx, out, llm.Event{Kind: llm.EventText, Text: t.text}) {
			llm.Emit(ctx, out, t.doneEvent(req.OneShot))
		}
	case t.completed && t.failure == "":
		emitError(ctx, out, errors.New("Codex finished without a reply"))
	case t.failure != "":
		emitError(ctx, out, errors.New("Codex failed: "+t.failure))
	case ctx.Err() != nil:
		emitError(ctx, out, ctx.Err())
	case timedOut:
		emitError(ctx, out, withStderr("Codex did not start in time", stderr))
	default:
		emitError(ctx, out, withStderr(p.endedMessage(t, waitErr), stderr))
	}
}

// readEvents reads lines until the stream ends, feeding each to the turn. It
// returns the first fatal error (nil on a normal end of stream). kill is
// called to stop a process that lingers after its last event.
func (p *Provider) readEvents(r io.Reader, t *turn, started *atomic.Bool, kill func()) error {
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
		if tooLong {
			t.skippedLong = true // maybe the reply itself; see turn.skippedLong
		}
		if len(line) > 0 && !tooLong {
			t.handle(line)
			if t.sawThread {
				started.Store(true)
			}
		}
		// After the turn ends the process should exit by itself. If it does
		// not within a few graces, stop it so the stream ends.
		if (t.completed || t.failure != "") && lingerTimer == nil {
			lingerTimer = time.AfterFunc(4*p.grace, kill)
			defer lingerTimer.Stop() // inside the loop, but the "== nil" test makes it run once
		}
		if err != nil {
			return nil // io.EOF: the stream is over; the caller decides what that means
		}
	}
}

// endedMessage is the text for a stream that stopped without a finished turn:
// a cut-off reply. The last error line from Codex and the exit status help
// tell "rate limited" from a crash.
func (p *Provider) endedMessage(t *turn, waitErr error) string {
	msg := "the reply ended unexpectedly"
	if t.lastError != "" {
		msg += " (" + t.lastError + ")"
	} else if waitErr != nil {
		msg += fmt.Sprintf(" (%v)", waitErr)
	}
	return msg
}

// withStderr builds an error from msg plus the last lines codex wrote to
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
