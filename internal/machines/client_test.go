package machines

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The client tests run the real client against a stand-in ssh written here:
// it ignores the options, drops the destination and runs the rest with sh -c,
// the way sshd hands a command to the login shell. The "remote" arbor is a
// small script the machine's saved path points at.

// fakeClock is a clock the test moves by hand. After never fires on its own:
// fire does it.
type fakeClock struct {
	mu    sync.Mutex
	now   time.Time
	waits []time.Duration
	chans []chan time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{now: time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.waits = append(c.waits, d)
	c.chans = append(c.chans, ch)
	return ch
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// fire ends the newest wait.
func (c *fakeClock) fire() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.chans[len(c.chans)-1] <- c.now
}

func (c *fakeClock) waited() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Duration{}, c.waits...)
}

// waitFor waits up to 15 seconds for ok to hold.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type rig struct {
	t     *testing.T
	dir   string
	ssh   string // the stand-in ssh
	args  string // where it writes the arguments it got
	env   string // where it writes its environment
	good  string // a file holding one good report line
	clock *fakeClock
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, dir: t.TempDir(), clock: newFakeClock()}
	r.args = filepath.Join(r.dir, "ssh-args")
	r.env = filepath.Join(r.dir, "ssh-env")
	r.ssh = r.script("ssh", "printf '%s\\n' \"$@\" > '"+r.args+"'\n"+
		"env > '"+r.env+"'\n"+
		"while [ $# -gt 0 ]; do a=$1; shift; if [ \"$a\" = -- ]; then shift; break; fi; done\n"+
		"exec /bin/sh -c \"$*\"\n")
	var buf bytes.Buffer
	if err := Encode(&buf, Snapshot{Host: "studio", Time: time.Now(), Rows: []Row{
		{ID: "claude:ab12", Project: "Personal", Runtime: "claude", Pane: "%12", Name: "planner", State: "working"},
	}}); err != nil {
		t.Fatal(err)
	}
	r.good = filepath.Join(r.dir, "good.jsonl")
	if err := os.WriteFile(r.good, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return r
}

// script writes an executable sh script and returns its path.
func (r *rig) script(name, body string) string {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		r.t.Fatal(err)
	}
	return path
}

// start watches a machine whose arbor is the script with this body.
func (r *rig) start(arborBody string) *Client {
	r.t.Helper()
	return r.startWith(r.ssh, Machine{Name: "studio", Dest: "studio.local", Arbor: r.script("arbor", arborBody)})
}

func (r *rig) startWith(ssh string, m Machine) *Client {
	r.t.Helper()
	c := Start(m, Config{SSH: ssh, Clock: r.clock, Env: []string{
		"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + r.dir, "ANTHROPIC_API_KEY=sentinel-key", "OPENAI_API_KEY=sentinel-key",
	}})
	r.t.Cleanup(c.Stop)
	return c
}

func phaseIs(c *Client, p Phase) func() bool { return func() bool { return c.Status().Phase == p } }

func TestClientSnapshotArrives(t *testing.T) {
	r := newRig(t)
	c := r.start("cat '" + r.good + "'; exec sleep 600\n")
	waitFor(t, "connected", phaseIs(c, Connected))
	s := c.Status()
	if s.Snap == nil || len(s.Snap.Rows) != 1 || s.Snap.Rows[0].Pane != "%12" || s.Words() != "connected" {
		t.Fatalf("status %+v", s)
	}
	args, _ := os.ReadFile(r.args)
	want := "-T\n-o\nBatchMode=yes\n-o\nConnectTimeout=8\n-o\nServerAliveInterval=15\n-o\nServerAliveCountMax=3\n--\nstudio.local\n"
	if !strings.HasPrefix(string(args), want) {
		t.Fatalf("ssh got:\n%s", args)
	}
	env, _ := os.ReadFile(r.env)
	if strings.Contains(string(env), "sentinel-key") {
		t.Fatalf("an API key reached ssh:\n%s", env)
	}
	// No report for a while: stale, and it says for how long.
	r.clock.advance(DefaultStaleAfter + time.Second)
	if s := c.Status(); s.Phase != Stale || s.Words() != "no report for 11s" {
		t.Fatalf("after %v without a report: %v %q", DefaultStaleAfter+time.Second, s.Phase, s.Words())
	}
}

func TestClientPutsUpABannerBeforeTheFirstLine(t *testing.T) {
	r := newRig(t)
	c := r.start("echo 'Welcome to studio'; echo; echo 'Last login: today'; cat '" + r.good + "'; exec sleep 600\n")
	waitFor(t, "connected", phaseIs(c, Connected))
}

func TestClientDropsJunkAfterTheFirstLine(t *testing.T) {
	r := newRig(t)
	c := r.start("cat '" + r.good + "'; echo 'not a report'; exec sleep 600\n")
	waitFor(t, "can't reach", phaseIs(c, Unreachable))
	if s := c.Status(); !strings.Contains(s.Reason, "bad report line") || s.Snap == nil {
		t.Fatalf("status %+v", s)
	}
	waitFor(t, "ssh ended", func() bool { return c.PID() == 0 })
}

func TestClientDropsAnOverlongLine(t *testing.T) {
	r := newRig(t)
	c := r.start("cat '" + r.good + "'; head -c 4194400 /dev/zero | tr '\\000' x; echo; exec sleep 600\n")
	waitFor(t, "can't reach", phaseIs(c, Unreachable))
	s := c.Status()
	if !strings.Contains(s.Reason, "longer than the limit") {
		t.Fatalf("reason %q", s.Reason)
	}
	if !strings.HasPrefix(s.Detail(), "can't reach studio.local: a report line was longer than the limit · last seen 0s ago") {
		t.Fatalf("detail %q", s.Detail())
	}
	waitFor(t, "ssh ended", func() bool { return c.PID() == 0 })
}

func TestClientSaysVersionMismatch(t *testing.T) {
	r := newRig(t)
	c := r.start("echo '{\"arbor_report\":2,\"host\":\"h\",\"rows\":[]}'; exec sleep 600\n")
	waitFor(t, "version mismatch", phaseIs(c, VersionMismatch))
	s := c.Status()
	if s.Words() != "update Arbor" || !strings.Contains(s.Detail(), "update Arbor on both machines") {
		t.Fatalf("%q / %q", s.Words(), s.Detail())
	}
}

func TestClientSaysNotInstalled(t *testing.T) {
	r := newRig(t)
	// A saved path where nothing is: the shell says "not found", exit 127.
	c := r.startWith(r.ssh, Machine{Name: "studio", Dest: "studio.local", Arbor: filepath.Join(r.dir, "nowhere", "arbor")})
	waitFor(t, "not installed", phaseIs(c, NotInstalled))
	if s := c.Status(); s.Words() != "not installed" || !strings.Contains(s.Detail(), "Arbor is not installed on studio.local") {
		t.Fatalf("%q / %q", s.Words(), s.Detail())
	}
	// No saved path and no arbor in any usual place: the finder's own words.
	for _, p := range []string{"/opt/homebrew/bin/arbor", "/usr/local/bin/arbor"} {
		if _, err := os.Stat(p); err == nil {
			return // the finder would find this computer's arbor
		}
	}
	c2 := r.startWith(r.ssh, Machine{Name: "mini", Dest: "mini"})
	waitFor(t, "not installed (finder)", phaseIs(c2, NotInstalled))
}

func TestClientSaysSSHWantsALogin(t *testing.T) {
	r := newRig(t)
	ssh := r.script("ssh-denied", "echo 'me@studio.local: Permission denied (publickey,password).' >&2; exit 255\n")
	c := r.startWith(ssh, Machine{Name: "studio", Dest: "studio.local"})
	waitFor(t, "needs a login", phaseIs(c, NeedsLogin))
	if d := c.Status().Detail(); !strings.Contains(d, "run ssh studio.local once in a terminal") {
		t.Fatalf("detail %q", d)
	}
	ssh2 := r.script("ssh-hostkey", "echo 'Host key verification failed.' >&2; exit 255\n")
	c2 := r.startWith(ssh2, Machine{Name: "mini", Dest: "mini"})
	waitFor(t, "needs a host-key answer", phaseIs(c2, NeedsLogin))
}

func TestClientCantReachThenRetriesWithAGrowingWait(t *testing.T) {
	r := newRig(t)
	ssh := r.script("ssh-refused", "echo 'ssh: connect to host studio.local port 22: Connection refused' >&2; exit 255\n")
	c := r.startWith(ssh, Machine{Name: "studio", Dest: "studio.local"})
	want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 60 * time.Second, 60 * time.Second}
	for i := range want {
		waitFor(t, "a wait", func() bool { return len(r.clock.waited()) == i+1 })
		s := c.Status()
		if s.Phase != Unreachable || s.Words() != "can't reach" ||
			s.Detail() != "can't reach studio.local: ssh: connect to host studio.local port 22: Connection refused · never reached" {
			t.Fatalf("try %d: %v %q", i+1, s.Phase, s.Detail())
		}
		if got := r.clock.waited(); got[i] != want[i] {
			t.Fatalf("waits %v, want %v", got, want[:i+1])
		}
		r.clock.fire()
	}
	waitFor(t, "seven tries", func() bool { return c.Connections() == 7 })
}

func TestClientReconnectsAfterTheReportEnds(t *testing.T) {
	r := newRig(t)
	c := r.start("cat '" + r.good + "'; exit 0\n")
	waitFor(t, "a wait after the end", func() bool { return len(r.clock.waited()) == 1 })
	s := c.Status()
	if s.Phase != Unreachable || s.Snap == nil || !strings.Contains(s.Detail(), "can't reach studio.local: the report ended · last seen 0s ago") {
		t.Fatalf("%v %q", s.Phase, s.Detail())
	}
	if got := r.clock.waited()[0]; got != FirstRetry {
		t.Fatalf("first wait %v", got)
	}
	r.clock.advance(3 * time.Minute)
	if d := c.Status().Detail(); !strings.Contains(d, "last seen 3m ago") {
		t.Fatalf("detail %q", d)
	}
	r.clock.fire()
	waitFor(t, "a second connection", func() bool { return c.Connections() == 2 })
	waitFor(t, "a second wait", func() bool { return len(r.clock.waited()) == 2 })
	// One line and gone again: not a connection to trust, so the wait grows.
	if got := r.clock.waited()[1]; got != 2*FirstRetry {
		t.Fatalf("a report that ends at once must not start the waits again: %v", got)
	}
}

func init() { silencePoll = 10 * time.Millisecond } // the silence watch looks often (on the fake clock)

// A remote that prints one line and exits, again and again, gets a growing
// wait; a connection that brought a report and lasted HealthyFor starts the
// waits again from the first.
func TestClientResetsTheWaitOnlyAfterAHealthyConnection(t *testing.T) {
	r := newRig(t)
	count, stop := filepath.Join(r.dir, "count"), filepath.Join(r.dir, "stop")
	c := r.start("n=$(cat '" + count + "' 2>/dev/null || echo 0); n=$((n+1)); echo $n > '" + count + "'\n" +
		"cat '" + r.good + "'\n" +
		"if [ $n -ge 3 ]; then while [ ! -f '" + stop + "' ]; do sleep 0.02; done; fi\n")
	waitFor(t, "a first wait", func() bool { return len(r.clock.waited()) == 1 })
	r.clock.fire()
	waitFor(t, "a second wait", func() bool { return len(r.clock.waited()) == 2 })
	r.clock.fire()
	waitFor(t, "the third connection, which stays", func() bool { return c.Connections() == 3 && c.Status().Phase == Connected })
	r.clock.advance(HealthyFor + time.Second) // more than the silence limit too: either way it ends
	os.WriteFile(stop, nil, 0o644)
	waitFor(t, "a third wait", func() bool { return len(r.clock.waited()) == 3 })
	if got := r.clock.waited(); got[0] != FirstRetry || got[1] != 2*FirstRetry || got[2] != FirstRetry {
		t.Fatalf("waits %v, want 5s 10s 5s", got)
	}
}

// A remote that never prints a line, and a report that stops printing after
// its first, are dropped after SilentFactor times the stale time and dialled
// again, with the reason in words.
func TestClientDropsASilentConnection(t *testing.T) {
	r := newRig(t)
	limit := SilentFactor * DefaultStaleAfter
	c := r.start("exec sleep 600\n")
	waitFor(t, "ssh running", func() bool { return c.PID() != 0 })
	r.clock.advance(limit - time.Second)
	time.Sleep(100 * time.Millisecond)
	if c.PID() == 0 || c.Status().Phase != Connecting {
		t.Fatalf("dropped before the limit: %+v", c.Status())
	}
	r.clock.advance(2 * time.Second)
	waitFor(t, "a wait after the silence", func() bool { return len(r.clock.waited()) == 1 })
	if s := c.Status(); s.Phase != Unreachable || !strings.Contains(s.Reason, "the report said nothing for 30s") {
		t.Fatalf("status %v %q", s.Phase, s.Reason)
	}
	waitFor(t, "ssh ended", func() bool { return c.PID() == 0 })

	r2 := newRig(t)
	c2 := r2.start("cat '" + r2.good + "'; exec sleep 600\n")
	waitFor(t, "connected", phaseIs(c2, Connected))
	r2.clock.advance(DefaultStaleAfter + time.Second)
	time.Sleep(100 * time.Millisecond)
	if s := c2.Status(); s.Phase != Stale || c2.PID() == 0 {
		t.Fatalf("stale but still connected expected: %v pid %d", s.Phase, c2.PID())
	}
	r2.clock.advance(limit)
	waitFor(t, "a wait after the wedge", func() bool { return len(r2.clock.waited()) == 1 })
	if s := c2.Status(); s.Phase != Unreachable || !strings.Contains(s.Reason, "no report for 30s") || s.Snap == nil {
		t.Fatalf("status %v %q", s.Phase, s.Reason)
	}
}

// alive reports whether a process, or any process in its group, still runs.
func alive(pid int) bool {
	return syscall.Kill(pid, 0) == nil || syscall.Kill(-pid, 0) == nil
}

func TestStopLeavesNothingRunning(t *testing.T) {
	r := newRig(t)
	c := r.start("cat '" + r.good + "'; sleep 600; sleep 600\n") // a child of its own, in ssh's group
	waitFor(t, "connected", phaseIs(c, Connected))
	pid := c.PID()
	if pid == 0 || !alive(pid) {
		t.Fatalf("no ssh running (pid %d)", pid)
	}
	stopped := make(chan struct{})
	go func() { c.Stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("Stop did not return")
	}
	waitFor(t, "ssh and its children gone", func() bool { return !alive(pid) })
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("pid %d: %v", pid, err)
	}
	if c.PID() != 0 {
		t.Fatal("the client still names a pid")
	}
	c.Stop() // a second Stop is harmless
}

func TestFleetFollowsTheSavedList(t *testing.T) {
	r := newRig(t)
	arbor := r.script("arbor", "cat '"+r.good+"'; exec sleep 600\n")
	f := NewFleet(Config{SSH: r.ssh, Clock: r.clock, Env: []string{"PATH=/usr/bin:/bin"}})
	defer f.Stop()
	a := Machine{Name: "a", Dest: "a", Arbor: arbor}
	b := Machine{Name: "b", Dest: "b", Arbor: arbor}
	f.Set([]Machine{b, a})
	waitFor(t, "both connected", func() bool {
		s := f.Statuses()
		return len(s) == 2 && s[0].Phase == Connected && s[1].Phase == Connected
	})
	if s := f.Statuses(); s[0].Machine.Name != "b" || s[1].Machine.Name != "a" {
		t.Fatalf("not in saved order: %v %v", s[0].Machine, s[1].Machine)
	}
	pid := f.Client("b").PID()
	f.Set([]Machine{a})
	if s := f.Statuses(); len(s) != 1 || s[0].Machine.Name != "a" || f.Client("b") != nil {
		t.Fatalf("b is still watched: %+v", s)
	}
	waitFor(t, "b's ssh gone", func() bool { return !alive(pid) })
	pa := f.Client("a").PID()
	f.Stop()
	waitFor(t, "a's ssh gone", func() bool { return !alive(pa) })
	if len(f.Statuses()) != 0 {
		t.Fatal("a stopped fleet still has machines")
	}
}

func TestStopKillsWhatSSHIsStartingAsItStops(t *testing.T) {
	r := newRig(t)
	for i := 0; i < 20; i++ {
		c := r.start("cat '" + r.good + "'; i=0; while [ $i -lt 50 ]; do sleep 3 & i=$((i+1)); done; wait\n")
		waitFor(t, "connected", phaseIs(c, Connected))
		pid := c.PID()
		c.Stop()
		if alive(pid) {
			t.Fatalf("round %d: Stop returned with something of ssh's group %d still running", i, pid)
		}
	}
}

func TestLeftoversAreKilledWhenSSHEndsOnItsOwn(t *testing.T) {
	r := newRig(t)
	pidFile := filepath.Join(r.dir, "sleep-pid")
	c := r.start("cat '" + r.good + "'; sleep 30 >/dev/null 2>&1 & echo $! > '" + pidFile + "'; exit 0\n")
	waitFor(t, "a wait after the end", func() bool { return len(r.clock.waited()) == 1 })
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 1 {
		t.Fatalf("pid file %q", b)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	deadline := time.Now().Add(2 * time.Second)
	for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		if time.Now().After(deadline) {
			t.Fatalf("the remote's background child %d still runs after ssh ended", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if s := c.Status(); s.Phase != Unreachable || strings.Contains(s.Reason, "would not end") {
		t.Fatalf("status %v %q", s.Phase, s.Reason)
	}
}

func lyingGroupKill(t *testing.T) {
	old, oldStop, oldSettle := killPG, stopSettle, groupSettle
	killPG = func(pgid int, sig syscall.Signal) error {
		_ = syscall.Kill(-pgid, sig)
		return nil
	}
	stopSettle, groupSettle = 20*time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { killPG, stopSettle, groupSettle = old, oldStop, oldSettle })
}

func TestAGroupThatWouldNotEndIsSaid(t *testing.T) {
	lyingGroupKill(t)
	r := newRig(t)
	c := r.start("cat '" + r.good + "'; exit 0\n")
	waitFor(t, "a wait after the end", func() bool { return len(r.clock.waited()) == 1 })
	if s := c.Status(); s.Phase != Unreachable || !strings.Contains(s.Reason, "would not end") {
		t.Fatalf("status %v %q", s.Phase, s.Reason)
	}

	c2 := r.start("cat '" + r.good + "'; exec sleep 600\n")
	waitFor(t, "connected", phaseIs(c2, Connected))
	c2.Stop()
	waitFor(t, "would not end, said after Stop", func() bool {
		s := c2.Status()
		return s.Phase == Unreachable && strings.Contains(s.Reason, "would not end")
	})
}

func TestNoGroupKillBelowTwo(t *testing.T) {
	old := killPG
	var called []int
	killPG = func(pgid int, sig syscall.Signal) error {
		called = append(called, pgid)
		return nil
	}
	t.Cleanup(func() { killPG = old })
	for _, pgid := range []int{1, 0, -1, -7} {
		if err := signalGroup(pgid, syscall.SIGKILL); !errors.Is(err, syscall.EINVAL) {
			t.Fatalf("pgid %d: %v", pgid, err)
		}
	}
	if emptyGroup(1, 30*time.Millisecond) {
		t.Fatal("group 1 counted as empty")
	}
	killUntil(0, make(chan struct{}))
	if len(called) != 0 {
		t.Fatalf("killed groups %v", called)
	}
}
