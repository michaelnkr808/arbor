// Package hooks runs the person's event hooks: the programs hooks.json names
// (docs/reference/hooks.md).
//
// The idea in plain words: when an agent needs you, finishes or is blocked,
// Arbor starts the person's own program once, hands it the facts as one JSON
// object on its standard input, and goes on without waiting. The program is
// started directly, never through a shell, so nothing an agent named can
// ever be read as a command. Each run has a time limit, a run that is still
// going when Arbor quits is stopped with it, and at most a few run at once,
// so a burst of events can't pile up processes.
package hooks

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
)

const (
	// Timeout is how long one run may take before its whole process group is
	// killed.
	Timeout = 10 * time.Second
	// MaxRunning is how many hooks may run at once; one more is dropped.
	MaxRunning = 4
	// maxOutput is how much of a run's output is kept, for the first line the
	// log shows. The rest is read and thrown away.
	maxOutput = 4096
	// MaxLingering is how many output pipes Arbor keeps draining after their
	// hook exited, because something the hook left in the background still
	// writes to them. Past it Arbor closes its end at once (that child's
	// writes then fail: it should send its output elsewhere itself).
	MaxLingering = 8
	// outputGrace is how long after the program exits Arbor waits for the
	// rest of what it wrote, when something in the background still holds
	// its output open.
	outputGrace = 100 * time.Millisecond
)

// Job is one run: an event word, the program and its arguments, the JSON for
// its standard input, and a key for "the same event of the same agent" (a
// second run of a key still running is dropped).
type Job struct {
	Event string
	Argv  []string
	Input []byte
	Key   string
}

// Result is how one run went.
type Result struct {
	Event   string
	Program string // argv[0]
	// Dropped is true when the job never ran: Why says why (too many running,
	// or the same event of the same agent still running, or Arbor quitting).
	Dropped bool
	Why     string
	// Err is nil when the program ran and exited 0. Otherwise it says how it
	// failed (could not start, exit status, killed at the time limit).
	Err error
	// Output is the first line of what the program printed, "" for none.
	Output string
	At     time.Time
}

// OK reports whether the run happened and worked.
func (r Result) OK() bool { return !r.Dropped && r.Err == nil }

// ErrTimeout is a run killed at its time limit.
var ErrTimeout = errors.New("killed after " + Timeout.String())

// Runner runs jobs. Its zero value is not usable: use New.
type Runner struct {
	// Dir is the folder each program starts in (Arbor's home).
	Dir string
	// Env is each program's environment (Arbor's own, without the AI key
	// variables). ARBOR_EVENT is added per run.
	Env []string
	// Timeout, Max and MaxLinger are Timeout, MaxRunning and MaxLingering;
	// tests change them.
	Timeout   time.Duration
	Max       int
	MaxLinger int

	mu      sync.Mutex
	stopped bool
	running map[string]bool        // the keys of the runs going now
	groups  map[*exec.Cmd]struct{} // their commands, to stop them all on quit
	wg      sync.WaitGroup         // the runs going now, for Stop
	linger  int                    // output pipes still drained after their hook exited
	now     func() time.Time
}

// New makes a Runner whose programs start in dir with env.
func New(dir string, env []string) *Runner {
	return &Runner{Dir: dir, Env: env, Timeout: Timeout, Max: MaxRunning, MaxLinger: MaxLingering,
		running: map[string]bool{}, groups: map[*exec.Cmd]struct{}{}, now: time.Now}
}

// Run runs one job to its end (or its limit) on the calling goroutine, so the
// caller runs it off the UI goroutine. It never runs more than Max at once,
// nor a key that is still running: such a job is dropped.
func (r *Runner) Run(j Job) Result {
	res := Result{Event: j.Event, At: r.now()}
	if len(j.Argv) > 0 {
		res.Program = j.Argv[0]
	}
	r.mu.Lock()
	switch {
	case r.stopped:
		res.Dropped, res.Why = true, "Arbor is quitting"
	case r.running[j.Key]:
		res.Dropped, res.Why = true, "the same hook for the same agent is still running"
	case len(r.running) >= r.Max:
		res.Dropped, res.Why = true, fmt.Sprintf("%d hooks are already running", len(r.running))
	}
	if res.Dropped {
		r.mu.Unlock()
		return res
	}
	r.running[j.Key] = true
	r.wg.Add(1)
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.running, j.Key)
		r.mu.Unlock()
		r.wg.Done()
	}()
	res.Err, res.Output = r.exec(j)
	return res
}

// exec starts the program directly (no shell), in a session and process
// group of its own (no controlling terminal), with the JSON on its standard input, and waits for that program only.
//
// Nothing a hook writes costs Arbor more than a fixed amount. The input is
// an unlinked temporary file of Arbor's own (its size is the JSON's). The
// output is a pipe whose write end the program gets as an open file, so
// Wait returns the moment the program exits, whatever still holds the pipe.
// A goroutine reads it into a fixed buffer, keeps the first maxOutput bytes
// and throws the rest away. When the program has exited and something it
// left in the background (a sound played with &, say) still holds the pipe,
// Arbor goes on draining and discarding until that child closes it, for at
// most MaxLinger such pipes at once; past that it closes its end.
//
// The time limit and Stop kill the whole process group only while the
// program itself is still running; what it left behind after exiting is its
// own business.
func (r *Runner) exec(j Job) (error, string) {
	if len(j.Argv) == 0 {
		return errors.New("no program"), ""
	}
	in, err := tempWith(j.Input)
	if err != nil {
		return fmt.Errorf("could not start: %w", err), ""
	}
	defer in.Close()
	pr, pw, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("could not start: %w", err), ""
	}
	cmd := exec.Command(j.Argv[0], j.Argv[1:]...)
	cmd.Dir = r.Dir
	cmd.Env = append(append([]string{}, r.Env...), "ARBOR_EVENT="+j.Event)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, pw, pw
	cmd.SysProcAttr = keys.NoTerminal()
	r.mu.Lock()
	if r.stopped { // Stop came between the check in Run and here
		r.mu.Unlock()
		pr.Close()
		pw.Close()
		return errors.New("Arbor is quitting"), ""
	}
	if err := cmd.Start(); err != nil {
		r.mu.Unlock()
		pr.Close()
		pw.Close()
		return fmt.Errorf("could not start: %w", err), ""
	}
	r.groups[cmd] = struct{}{} // in the map exactly while the program runs
	r.mu.Unlock()
	pw.Close() // the program (and its children) hold the only write ends now
	out := &capture{}
	drained := make(chan struct{})
	go func() { out.drain(pr); close(drained) }()
	timedOut := false
	limit := time.AfterFunc(r.Timeout, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, running := r.groups[cmd]; running {
			timedOut = true
			_ = killGroup(cmd)
		}
	})
	err = cmd.Wait() // the output is an *os.File: this returns when the program exits
	limit.Stop()
	r.mu.Lock()
	delete(r.groups, cmd)
	killed := timedOut
	r.mu.Unlock()
	select { // the last of what the program wrote, or EOF when nothing else holds the pipe
	case <-drained:
	case <-time.After(outputGrace):
	}
	first := out.firstLine()
	r.release(pr, drained)
	// The limit kills a program still running then. One that exited on its
	// own just as the limit came (its exit was not yet taken in) keeps its
	// own result.
	var exit *exec.ExitError
	onItsOwn := err == nil || errors.As(err, &exit) && exit.Exited()
	if killed && !onItsOwn {
		return ErrTimeout, first
	}
	if err != nil {
		if exit != nil {
			if exit.Exited() {
				return fmt.Errorf("exit status %d", exit.ExitCode()), first
			}
			return fmt.Errorf("ended by a signal (%v)", exit.ProcessState), first
		}
		return err, first
	}
	return nil, first
}

// release lets go of a run's output pipe: at once when nothing writes to it
// any more, else after a background child closes it, drained meanwhile (at
// most MaxLinger at once; past that it is closed now).
func (r *Runner) release(pr *os.File, drained <-chan struct{}) {
	select {
	case <-drained:
		pr.Close()
		return
	default:
	}
	r.mu.Lock()
	keep := r.linger < r.MaxLinger
	if keep {
		r.linger++
	}
	r.mu.Unlock()
	if !keep {
		pr.Close() // the drain goroutine's read fails and it ends
		return
	}
	go func() {
		<-drained
		pr.Close()
		r.mu.Lock()
		r.linger--
		r.mu.Unlock()
	}()
}

// Lingering is how many output pipes are still drained after their hook
// exited.
func (r *Runner) Lingering() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.linger
}

// capture keeps the first maxOutput bytes read from a pipe.
type capture struct {
	mu   sync.Mutex
	kept []byte
}

// drain reads the pipe to its end (or until it is closed) through one fixed
// buffer, keeping the first maxOutput bytes and throwing the rest away.
func (c *capture) drain(f *os.File) {
	buf := make([]byte, 32*1024)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			c.mu.Lock()
			if room := maxOutput - len(c.kept); room > 0 {
				c.kept = append(c.kept, buf[:min(room, n)]...)
			}
			c.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

// firstLine is the first line that says something in what was kept.
func (c *capture) firstLine() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, l := range strings.Split(string(c.kept), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// tempWith is an unlinked temporary file holding data, read from its start.
func tempWith(data []byte) (*os.File, error) {
	f, err := os.CreateTemp("", "arbor-hook-*")
	if err != nil {
		return nil, err
	}
	_ = os.Remove(f.Name()) // gone from the folder; the open file lives on
	if _, err := f.Write(data); err != nil {
		f.Close()
		return nil, err
	}
	if _, err := f.Seek(0, 0); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Stop kills every run whose program is still running (its whole process
// group) and refuses new ones, then waits for the runs to end. Arbor calls it
// when it quits. What a program left in the background after it exited is not
// Arbor's, and is left alone.
func (r *Runner) Stop() {
	r.mu.Lock()
	r.stopped = true
	for cmd := range r.groups {
		_ = killGroup(cmd)
	}
	r.mu.Unlock()
	r.wg.Wait()
}

// killGroup kills the process group a command leads.
func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}

// CleanEnv is the environment hooks get: Arbor's own without the AI key
// variables (the same list every program Arbor starts leaves out).
func CleanEnv() []string { return keys.Environ(nil) }
