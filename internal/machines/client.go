package machines

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// This file is the laptop side of machines: one client per saved machine
// keeps `ssh MACHINE arbor report` running and remembers the latest snapshot.
//
// The idea in plain words: each client is a goroutine that runs ssh, reads
// what the report prints line by line, and keeps only the newest good line.
// The Agents list never waits on it: it asks for the latest status, which
// is in memory. When ssh ends, the client says why in plain words (can't
// reach, Arbor not installed there, another Arbor version, ssh wanting a
// password) and tries again after a wait that grows from 5 seconds to a
// minute. Stopping a client kills ssh and everything it started and waits for
// the goroutine to end, so nothing is left behind.
//
// ssh runs with BatchMode on, so it never asks a question on Arbor's screen:
// a machine that needs a password or a host-key answer is reported as such,
// and the owner runs ssh once in a terminal to settle it. The AI key
// variables are removed from its environment (keys.StrippedEnv), as for
// everything Arbor runs. ARBOR_SSH may name another ssh program (tests use a
// stand-in; a wrapper can add -F).

// Phase is how a machine is doing.
type Phase int

// The phases, in the words the list uses (see Status.Words).
const (
	Connecting      Phase = iota // ssh is starting; no report on this connection yet
	Connected                    // reports arrive
	Stale                        // connected, but no report for about three polls
	Unreachable                  // ssh ended or failed; Reason says why
	NotInstalled                 // arbor is not on that machine (exit 127)
	VersionMismatch              // the other Arbor writes another wire version
	NeedsLogin                   // ssh wanted a password or a host-key answer
)

// Retry waits: the first wait after ssh ends, doubled each time up to the
// most. A connection that brought a good line and lasted HealthyFor starts
// again from the first; a remote that prints one line and exits is not
// redialled every few seconds for ever.
const (
	FirstRetry = 5 * time.Second
	MaxRetry   = 60 * time.Second
	HealthyFor = time.Minute
)

// SilentFactor times StaleAfter is how long a connection may go without a
// single line (also before its first) before it is dropped and dialled again:
// a report that wedged, or a remote that never answers, does not stay
// "connecting…" or "no report for …" for ever.
const SilentFactor = 3

// silencePoll is how often a connection looks at how long it has been
// silent (on the client's clock). A test makes it shorter.
var silencePoll = time.Second

// DefaultStaleAfter is how long without a report makes a connected machine
// stale when nothing else is set: about three of the report's polls (3 s
// each by default). A report that polls more slowly is allowed three of its
// own gaps.
const DefaultStaleAfter = 10 * time.Second

// maxBanner is how many lines that are not a report are put up with before
// the first good one (a login banner, a fortune). After the first good line,
// any line that is not a report ends the connection.
const maxBanner = 20

// stderrLines is how many of ssh's last error lines are kept for the reason.
const stderrLines = 4

// Status is what is known about one machine at one moment.
type Status struct {
	Machine Machine
	Phase   Phase
	// Snap is the newest good snapshot, nil before the first. It is kept
	// through trouble, so the list can still show the last rows (faint).
	Snap *Snapshot
	// LastSeen is when the newest good line arrived, on this computer's
	// clock; zero before the first.
	LastSeen time.Time
	// Reason is the cause in words for Unreachable (ssh's own last error
	// line, or what was wrong with the report) and VersionMismatch.
	Reason string
	// At is when this status was read; the ages in Words and Detail count to it.
	At time.Time
}

// Words is the machine's state in a few words, for its heading.
func (s Status) Words() string {
	switch s.Phase {
	case Connecting:
		if s.Snap != nil {
			return "reconnecting…"
		}
		return "connecting…"
	case Connected:
		return "connected"
	case Stale:
		return "no report for " + Ago(s.At.Sub(s.LastSeen))
	case Unreachable:
		return "can't reach"
	case NotInstalled:
		return "not installed"
	case VersionMismatch:
		return "update Arbor"
	case NeedsLogin:
		return "ssh needs you"
	}
	return ""
}

// Detail is the state in a sentence: what is wrong and what to do about it.
func (s Status) Detail() string {
	dest := s.Machine.Dest
	switch s.Phase {
	case Connecting:
		if s.Snap != nil {
			return "connecting to " + dest + " again · " + s.seen()
		}
		return "connecting to " + dest
	case Connected:
		return "connected to " + dest + " · last report " + Ago(s.At.Sub(s.LastSeen)) + " ago"
	case Stale:
		return "no report from " + dest + " for " + Ago(s.At.Sub(s.LastSeen)) + ": showing the last one"
	case Unreachable:
		why := s.Reason
		if why == "" {
			why = "ssh ended"
		}
		return "can't reach " + dest + ": " + why + " · " + s.seen()
	case NotInstalled:
		return "Arbor is not installed on " + dest + " (or not where it was saved): install it there, or save its path with :machine add"
	case VersionMismatch:
		if s.Reason != "" {
			return s.Reason
		}
		return "that machine runs another version of Arbor: update Arbor on both machines to the same version"
	case NeedsLogin:
		return "ssh wants a password or a host-key answer: run ssh " + dest + " once in a terminal"
	}
	return ""
}

// seen is "last seen 5m ago", or "never reached".
func (s Status) seen() string {
	if s.LastSeen.IsZero() {
		return "never reached"
	}
	return "last seen " + Ago(s.At.Sub(s.LastSeen)) + " ago"
}

// Ago says a duration in a few characters: "12s", "5m", "3h", "2d".
func Ago(d time.Duration) string {
	switch {
	case d < 0:
		d = 0
		fallthrough
	case d < time.Minute:
		return strconv.Itoa(int(d/time.Second)) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	}
	return strconv.Itoa(int(d/(24*time.Hour))) + "d"
}

// Clock is the time as the client sees it; tests move it by hand.
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Config is what every client of a fleet shares.
type Config struct {
	// SSH is the ssh program; "" means the ARBOR_SSH variable, else "ssh".
	SSH string
	// Clock is nil for the real one.
	Clock Clock
	// StaleAfter is how long without a report makes a connected machine
	// stale; 0 means DefaultStaleAfter.
	StaleAfter time.Duration
	// Env is the environment ssh gets; nil means this process's minus the
	// AI key variables (keys.Environ).
	Env []string
}

// filled is the config with every default filled in.
func (c Config) filled() Config {
	if c.SSH == "" {
		c.SSH = SSHProgram()
	}
	if c.Clock == nil {
		c.Clock = realClock{}
	}
	if c.StaleAfter <= 0 {
		c.StaleAfter = DefaultStaleAfter
	}
	if c.Env == nil {
		c.Env = keys.Environ(nil)
	} else {
		c.Env = withoutKeys(c.Env)
	}
	return c
}

// withoutKeys drops the AI key variables from an environment given by hand.
func withoutKeys(env []string) []string {
	strip := keys.StrippedEnv()
	out := []string{}
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		keep := true
		for _, s := range strip {
			if s == name {
				keep = false
			}
		}
		if keep {
			out = append(out, kv)
		}
	}
	return out
}

// SSHArgs are the arguments ssh gets for a remote command on m: no terminal,
// never a question, a short connect timeout, and a check that the link is
// alive every 15 seconds (three missed answers end it).
func SSHArgs(m Machine, remote string) []string {
	return []string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=8",
		"-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3", "--", m.Dest, remote}
}

// Client keeps one machine's report running.
type Client struct {
	machine Machine
	cfg     Config
	cancel  context.CancelFunc
	done    chan struct{}

	mu    sync.Mutex
	st    Status
	gap   time.Duration // between the last two good lines: the report's own poll
	pid   int           // the running ssh's pid, 0 when none
	conns int           // connections started, for tests
	heard time.Time     // when the running connection last gave a line (or started)
}

// Start starts watching m. Stop ends it.
func Start(m Machine, cfg Config) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{machine: m, cfg: cfg.filled(), cancel: cancel, done: make(chan struct{})}
	c.st = Status{Machine: m, Phase: Connecting}
	go c.run(ctx)
	return c
}

// Machine is the machine this client watches.
func (c *Client) Machine() Machine { return c.machine }

// Status is the latest status. It never waits on ssh.
func (c *Client) Status() Status {
	c.mu.Lock()
	s, gap := c.st, c.gap
	c.mu.Unlock()
	s.At = c.cfg.Clock.Now()
	if s.Phase == Connected && s.At.Sub(s.LastSeen) > max(c.cfg.StaleAfter, 3*gap) {
		s.Phase = Stale
	}
	return s
}

// PID is the running ssh's process id, 0 while none runs.
func (c *Client) PID() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pid
}

// Connections is how many times ssh was started.
func (c *Client) Connections() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conns
}

// Stop kills ssh (and everything it started) and waits for the client's
// goroutine to end. It is safe to call more than once.
func (c *Client) Stop() {
	c.cancel()
	<-c.done
}

// run connects again and again until Stop.
func (c *Client) run(ctx context.Context) {
	defer close(c.done)
	wait := FirstRetry
	for {
		began := c.cfg.Clock.Now()
		good := c.connect(ctx)
		if ctx.Err() != nil {
			return
		}
		if good && c.cfg.Clock.Now().Sub(began) >= HealthyFor {
			wait = FirstRetry
		}
		select {
		case <-ctx.Done():
			return
		case <-c.cfg.Clock.After(wait):
		}
		wait = min(wait*2, MaxRetry)
	}
}

// update changes the status under the lock.
func (c *Client) update(fn func(s *Status)) {
	c.mu.Lock()
	fn(&c.st)
	c.mu.Unlock()
}

// connect runs ssh once, to its end. It is true when a good line arrived.
func (c *Client) connect(ctx context.Context) (good bool) {
	conn, drop := context.WithCancel(ctx)
	defer drop()
	cmd := exec.CommandContext(conn, c.cfg.SSH, SSHArgs(c.machine, RemoteCommand(c.machine, "report"))...)
	cmd.Env = c.cfg.Env
	cmd.Stdin = nil // /dev/null: ssh can never read a key press
	tail := &errTail{}
	cmd.Stderr = tail
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // its own group, so a stop reaches all it started
	ended := make(chan struct{})
	var killing chan struct{}
	cmd.Cancel = func() error {
		err := killGroup(cmd)
		killing = make(chan struct{})
		go func() {
			defer close(killing)
			killUntil(cmd.Process.Pid, ended)
		}()
		return err
	}
	cmd.WaitDelay = 2 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err == nil {
		c.update(func(s *Status) { s.Phase = Connecting })
		err = cmd.Start()
	}
	if err != nil {
		c.update(func(s *Status) { s.Phase, s.Reason = Unreachable, "can't run "+c.cfg.SSH+": "+err.Error() })
		return false
	}
	c.mu.Lock()
	c.pid, c.conns, c.heard = cmd.Process.Pid, c.conns+1, c.cfg.Clock.Now()
	c.mu.Unlock()
	var silent atomic.Bool // the watch below dropped the connection
	limit := SilentFactor * c.cfg.StaleAfter
	go func() {
		tick := time.NewTicker(silencePoll)
		defer tick.Stop()
		for {
			select {
			case <-conn.Done():
				return
			case <-tick.C:
			}
			c.mu.Lock()
			quiet := c.cfg.Clock.Now().Sub(c.heard)
			c.mu.Unlock()
			if quiet >= limit {
				silent.Store(true)
				drop()
				return
			}
		}
	}()
	defer func() {
		c.mu.Lock()
		c.pid = 0
		c.mu.Unlock()
	}()

	var decided bool // the stream itself said what went wrong
	r := bufio.NewReaderSize(stdout, 64<<10)
	junk := 0
	for {
		line, tooLong, err := readLine(r)
		if tooLong {
			c.update(func(s *Status) { s.Phase, s.Reason = Unreachable, "a report line was longer than the limit" })
			decided = true
			drop()
			break
		}
		if err != nil {
			break // the end of the output: ssh is ending
		}
		c.mu.Lock()
		c.heard = c.cfg.Clock.Now()
		c.mu.Unlock()
		snap, derr := Decode(line)
		if derr == nil {
			now := c.cfg.Clock.Now()
			c.mu.Lock()
			if good && !c.st.LastSeen.IsZero() {
				c.gap = now.Sub(c.st.LastSeen)
			}
			c.st.Phase, c.st.Snap, c.st.LastSeen, c.st.Reason = Connected, &snap, now, ""
			c.mu.Unlock()
			good = true
			continue
		}
		var ve *VersionError
		if errors.As(derr, &ve) {
			c.update(func(s *Status) { s.Phase, s.Reason = VersionMismatch, derr.Error() })
			decided = true
			drop()
			break
		}
		if !good && junk < maxBanner {
			junk++ // a login banner or the like before the report starts
			continue
		}
		why := "a bad report line (" + Clean(derr.Error(), 120) + ")"
		if !good {
			why = "the other side printed something that is not a report"
		}
		c.update(func(s *Status) { s.Phase, s.Reason = Unreachable, why })
		decided = true
		drop()
		break
	}
	werr := cmd.Wait()
	close(ended)
	if killing != nil {
		<-killing
	}
	pgid := cmd.Process.Pid
	if ctx.Err() != nil {
		if !emptyGroup(pgid, stopSettle) {
			go func() {
				if !emptyGroup(pgid, groupSettle) {
					c.update(leftover(pgid))
				}
			}()
		}
		return good
	}
	if !emptyGroup(pgid, groupSettle) {
		c.update(leftover(pgid))
		return good
	}
	if decided {
		return good
	}
	if silent.Load() {
		why := "the report said nothing for " + Ago(limit)
		if good {
			why = "no report for " + Ago(limit)
		}
		c.update(func(s *Status) { s.Phase, s.Reason = Unreachable, why+"; connecting again" })
		return good
	}
	code := 0
	var ee *exec.ExitError
	if errors.As(werr, &ee) {
		code = ee.ExitCode()
	} else if werr != nil {
		code = -1
	}
	text := tail.text()
	c.update(func(s *Status) {
		switch {
		case code == 127 || strings.Contains(text, NotInstalledText):
			s.Phase, s.Reason = NotInstalled, ""
		case code == 255 && wantsLogin(text):
			s.Phase, s.Reason = NeedsLogin, ""
		default:
			s.Phase, s.Reason = Unreachable, tail.last()
			if s.Reason == "" && code > 0 {
				s.Reason = "ssh ended with status " + strconv.Itoa(code)
			} else if s.Reason == "" {
				s.Reason = "the report ended"
			}
		}
	})
	return good
}

// readLine reads one line, the newline left out. A line longer than MaxLine
// is not read to its end: tooLong is true and the connection is dropped.
func readLine(r *bufio.Reader) (line []byte, tooLong bool, err error) {
	var buf []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(buf)+len(frag) > MaxLine+2 { // room for "\r\n"
			return nil, true, nil
		}
		buf = append(buf, frag...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil && !(errors.Is(err, io.EOF) && len(buf) > 0) {
			return nil, false, err
		}
		trimmed := strings.TrimRight(string(buf), "\r\n")
		if len(trimmed) > MaxLine {
			return nil, true, nil
		}
		return []byte(trimmed), false, nil
	}
}

// killGroup kills ssh and everything in its process group.
func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	_ = signalGroup(cmd.Process.Pid, syscall.SIGKILL)
	return cmd.Process.Kill()
}

var (
	stopSettle  = 200 * time.Millisecond
	groupSettle = 5 * time.Second
	killPG      = func(pgid int, sig syscall.Signal) error { return syscall.Kill(-pgid, sig) }
)

func signalGroup(pgid int, sig syscall.Signal) error {
	if pgid <= 1 {
		return syscall.EINVAL
	}
	return killPG(pgid, sig)
}

func leftover(pgid int) func(s *Status) {
	return func(s *Status) {
		s.Phase, s.Reason = Unreachable, "something ssh started (process group "+strconv.Itoa(pgid)+") would not end"
	}
}

func killUntil(pgid int, ended <-chan struct{}) {
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ended:
			return
		case <-tick.C:
		}
		if signalGroup(pgid, syscall.SIGKILL) != nil {
			return
		}
	}
}

func emptyGroup(pgid int, within time.Duration) bool {
	deadline := time.Now().Add(within)
	for {
		if errors.Is(signalGroup(pgid, syscall.SIGKILL), syscall.ESRCH) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// loginWords are what ssh says when it wanted to ask something (a password,
// a passphrase, whether to trust a host key) and BatchMode stopped it.
var loginWords = []string{
	"permission denied", "host key verification failed", "no matching host key",
	"host key is known", "remote host identification has changed", "authenticity of host",
	"passphrase", "password", "keyboard-interactive", "too many authentication failures",
}

func wantsLogin(text string) bool {
	low := strings.ToLower(text)
	for _, w := range loginWords {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}

// errTail keeps the last few lines ssh wrote to stderr, cleaned for one line
// each (no control characters, cut short).
type errTail struct {
	mu    sync.Mutex
	lines []string
	part  string
}

func (t *errTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	text := t.part + string(p)
	parts := strings.Split(text, "\n")
	t.part = parts[len(parts)-1]
	if len(t.part) > 4096 {
		t.part = t.part[:4096]
	}
	for _, l := range parts[:len(parts)-1] {
		t.add(l)
	}
	return len(p), nil
}

func (t *errTail) add(l string) {
	l = strings.TrimSpace(Clean(strings.TrimRight(l, "\r"), 200))
	if l == "" {
		return
	}
	t.lines = append(t.lines, l)
	if len(t.lines) > stderrLines {
		t.lines = t.lines[len(t.lines)-stderrLines:]
	}
}

// text is every kept line, the unfinished one too.
func (t *errTail) text() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	all := append([]string{}, t.lines...)
	if p := strings.TrimSpace(Clean(t.part, 200)); p != "" {
		all = append(all, p)
	}
	return strings.Join(all, "\n")
}

// last is the last line that says something, "" when there is none.
func (t *errTail) last() string {
	lines := strings.Split(t.text(), "\n")
	return lines[len(lines)-1]
}

// Fleet is every saved machine's client.
type Fleet struct {
	cfg     Config
	mu      sync.Mutex
	list    []Machine
	clients map[string]*Client
	stopped bool
}

// NewFleet makes an empty fleet; Set starts its clients.
func NewFleet(cfg Config) *Fleet {
	return &Fleet{cfg: cfg, clients: map[string]*Client{}}
}

// Set makes the fleet watch exactly these machines, in this order: a new
// machine (or one whose destination or path changed) gets a client, and a
// machine no longer in the list has its client stopped.
func (f *Fleet) Set(list []Machine) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopped {
		return
	}
	want := map[string]Machine{}
	for _, m := range list {
		want[m.Name] = m
	}
	for name, c := range f.clients {
		if m, ok := want[name]; !ok || m != c.Machine() {
			c.Stop()
			delete(f.clients, name)
		}
	}
	for _, m := range list {
		if _, ok := f.clients[m.Name]; !ok {
			f.clients[m.Name] = Start(m, f.cfg)
		}
	}
	f.list = append([]Machine{}, list...)
}

// Machines is the list the fleet watches, in saved order.
func (f *Fleet) Machines() []Machine {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Machine{}, f.list...)
}

// Statuses is every machine's latest status, in saved order. It never waits
// on ssh.
func (f *Fleet) Statuses() []Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Status, 0, len(f.list))
	for _, m := range f.list {
		if c, ok := f.clients[m.Name]; ok {
			out = append(out, c.Status())
		}
	}
	return out
}

// Client is the client of the machine called name, nil when there is none.
func (f *Fleet) Client(name string) *Client {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clients[name]
}

// Stop stops every client and waits for them; the fleet then stays empty.
func (f *Fleet) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for name, c := range f.clients {
		c.Stop()
		delete(f.clients, name)
	}
	f.list, f.stopped = nil, true
}
