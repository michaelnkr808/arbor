package app

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// This file runs the person's own palette commands (owncmds.go,
// docs/reference/your-commands.md): one text handed to sh -c, off the UI
// goroutine.
//
// The idea in plain words: each run is a shell of its own, in a session and
// process group of its own (no terminal), with no standard input and a time
// limit. The runner remembers
// what runs, so the same command never runs twice at once on the same agent,
// and so Arbor can end every one of them (the whole group, whatever the
// script started) when it quits. What the script prints is kept up to a fixed
// size, its start and its end, so a script that prints without end costs no
// memory.

const (
	// ownHeadMax and ownTailMax are how much of a run's output is kept: its
	// first and its last bytes. What lies between is counted, not kept.
	ownHeadMax = 16 << 10
	ownTailMax = 4 << 10
	// ownOutputGrace is how long after the shell exits Arbor waits for the
	// rest of what it wrote, when something it left in the background still
	// holds its output.
	ownOutputGrace = 200 * time.Millisecond
	// ownStopWait is the longest quitting waits for the runs it ended.
	ownStopWait = 3 * time.Second
)

// ownShell is the shell a command's text is handed to.
const ownShell = "/bin/sh"

// errOwnQuitting is a run refused or ended because Arbor quits.
var errOwnQuitting = errors.New("Arbor is quitting")

// ownJob is one run.
type ownJob struct {
	Key     string // the command's name and its agent (or project): one run of a key at a time
	Script  string // handed to sh -c
	Dir     string
	Env     []string
	Timeout time.Duration
}

// ownResult is how one run went.
type ownResult struct {
	// Err is nil when the shell exited 0. ErrStart is set when it never
	// started.
	Err      error
	ErrStart error
	Exit     int  // the exit status, when it exited on its own
	TimedOut bool // ended at its time limit
	Quit     bool // ended because Arbor quits
	Out      ownOutput
}

// ownRunner runs jobs. Its zero value is ready to use.
type ownRunner struct {
	mu      sync.Mutex
	stopped bool
	keys    map[string]bool         // claimed keys: running or about to
	groups  map[*exec.Cmd]time.Time // the shells running now
	names   map[*exec.Cmd]string
	grace   time.Duration // ownOutputGrace; tests change it
}

// claim marks a key as running, on the UI goroutine, before the run starts:
// false when it already runs (the second try starts nothing) or Arbor quits.
func (r *ownRunner) claim(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped || r.keys[key] {
		return false
	}
	if r.keys == nil {
		r.keys = map[string]bool{}
	}
	r.keys[key] = true
	return true
}

// quitting reports whether stop was called: no run is taken any more.
func (r *ownRunner) quitting() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stopped
}

// busy reports whether a key runs now.
func (r *ownRunner) busy(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.keys[key]
}

func (r *ownRunner) oneRunning() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	first := ""
	for key := range r.keys {
		if name, _, _ := strings.Cut(key, "\x00"); first == "" || name < first {
			first = name
		}
	}
	return first
}

func (r *ownRunner) shells() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Sorted(maps.Values(r.names))
}

// running is how many runs are going now.
func (r *ownRunner) running() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.keys)
}

// run runs a claimed job to its end on the calling goroutine and gives the
// claim back.
func (r *ownRunner) run(j ownJob) ownResult {
	defer func() {
		r.mu.Lock()
		delete(r.keys, j.Key)
		r.mu.Unlock()
	}()
	return r.exec(j)
}

// exec starts the shell in its own session (and so its own process group,
// with no controlling terminal) with the job's folder and
// environment, no standard input, and its output on a pipe whose write end
// the shell holds as an open file (so Wait returns the moment the shell
// exits, whatever still holds the pipe). The time limit and stop kill the
// whole group while the shell itself runs.
func (r *ownRunner) exec(j ownJob) ownResult {
	var res ownResult
	if fi, err := os.Stat(j.Dir); err != nil || !fi.IsDir() {
		res.ErrStart = errors.New("its folder is gone (" + j.Dir + ")")
		return res
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		res.ErrStart = err
		return res
	}
	cmd := exec.Command(ownShell, "-c", j.Script)
	cmd.Dir, cmd.Env = j.Dir, j.Env
	cmd.Stdin = nil // /dev/null
	cmd.Stdout, cmd.Stderr = pw, pw
	cmd.SysProcAttr = keys.NoTerminal()
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		pr.Close()
		pw.Close()
		res.ErrStart, res.Quit = errOwnQuitting, true
		return res
	}
	if err := cmd.Start(); err != nil {
		r.mu.Unlock()
		pr.Close()
		pw.Close()
		res.ErrStart = err
		return res
	}
	if r.groups == nil {
		r.groups = map[*exec.Cmd]time.Time{}
		r.names = map[*exec.Cmd]string{}
	}
	r.groups[cmd] = time.Now()
	r.names[cmd], _, _ = strings.Cut(j.Key, "\x00")
	r.mu.Unlock()
	pw.Close()
	out := &ownCapture{}
	drained := make(chan struct{})
	go func() { out.drain(pr); close(drained) }()
	timedOut := false
	limit := time.AfterFunc(j.Timeout, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, on := r.groups[cmd]; on {
			timedOut = true
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	})
	err = cmd.Wait()
	limit.Stop()
	r.mu.Lock()
	delete(r.groups, cmd)
	delete(r.names, cmd)
	killed, quit := timedOut, r.stopped
	r.mu.Unlock()
	grace := r.grace
	if grace == 0 {
		grace = ownOutputGrace
	}
	select {
	case <-drained:
	case <-time.After(grace):
	}
	pr.Close() // a child left in the background now writes to a closed pipe
	res.Out = out.result()
	var exit *exec.ExitError
	onItsOwn := err == nil || errors.As(err, &exit) && exit.Exited()
	switch {
	case killed && !onItsOwn:
		res.TimedOut = true
		res.Err = errors.New("stopped at its time limit")
	case quit && !onItsOwn:
		res.Quit = true
		res.Err = errOwnQuitting
	case err != nil && exit != nil && exit.Exited():
		res.Exit, res.Err = exit.ExitCode(), err
	case err != nil:
		res.Exit, res.Err = -1, err
	}
	return res
}

// stop kills every run's whole process group, refuses new runs and waits a
// little for the shells it killed to be gone. Arbor calls it when it quits.
func (r *ownRunner) stop() {
	r.mu.Lock()
	r.stopped = true
	for cmd := range r.groups {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	r.mu.Unlock()
	for end := time.Now().Add(ownStopWait); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		r.mu.Lock()
		left := len(r.groups)
		r.mu.Unlock()
		if left == 0 {
			return
		}
	}
}

// ownOutput is what a run printed: its first and last bytes, and how many
// there were in all.
type ownOutput struct {
	Head, Tail []byte
	Total      int64
}

// whole reports whether all the output was kept.
func (o ownOutput) whole() bool { return o.Total <= int64(len(o.Head)+len(o.Tail)) }

// parts is the output as kept when it was cut: its start up to the last
// whole line, its end from the first whole line, and how many bytes lie
// between. The partial line at each edge of the cut goes too, so no key
// lying across an edge leaves a piece too short for the masking to know
// (logview.MaskSecrets) where the rest of it was.
func (o ownOutput) parts() (head, tail string, left int64) {
	head, tail = string(o.Head), string(o.Tail)
	if i := strings.LastIndexByte(head, '\n'); i >= 0 {
		head = head[:i+1]
	} else {
		head = ""
	}
	if i := strings.IndexByte(tail, '\n'); i >= 0 {
		tail = tail[i+1:]
	} else {
		tail = ""
	}
	return head, tail, o.Total - int64(len(head)+len(tail))
}

// text is the output as kept: the whole of it when it fit, else its start, a
// line saying how much was left out, and its end (parts).
func (o ownOutput) text() string {
	if o.whole() {
		return string(o.Head) + string(o.Tail)
	}
	head, tail, left := o.parts()
	return head + "… " + strconv.FormatInt(left, 10) + " bytes left out …\n" + tail
}

// firstLine is the first line that says something.
func (o ownOutput) firstLine() string {
	text := string(o.Head) + string(o.Tail)
	if !o.whole() {
		text, _, _ = o.parts()
	}
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// lastLine is the last line that says something.
func (o ownOutput) lastLine() string {
	lines := strings.Split(string(o.Head)+string(o.Tail), "\n")
	if !o.whole() {
		_, tail, _ := o.parts()
		lines = strings.Split(tail, "\n")
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

// ownCapture keeps the first ownHeadMax bytes read and the last ownTailMax
// after them.
type ownCapture struct {
	mu    sync.Mutex
	head  []byte
	tail  []byte
	total int64
}

// drain reads the pipe to its end (or until it is closed) through one fixed
// buffer.
func (c *ownCapture) drain(f *os.File) {
	buf := make([]byte, 32<<10)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			c.add(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func (c *ownCapture) add(p []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.total += int64(len(p))
	if room := ownHeadMax - len(c.head); room > 0 {
		k := min(room, len(p))
		c.head = append(c.head, p[:k]...)
		p = p[k:]
	}
	if len(p) == 0 {
		return
	}
	c.tail = append(c.tail, p...)
	if over := len(c.tail) - ownTailMax; over > 0 {
		c.tail = append(c.tail[:0:0], c.tail[over:]...)
	}
}

func (c *ownCapture) result() ownOutput {
	c.mu.Lock()
	defer c.mu.Unlock()
	return ownOutput{Head: append([]byte(nil), c.head...), Tail: append([]byte(nil), c.tail...), Total: c.total}
}
