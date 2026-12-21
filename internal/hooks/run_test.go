package hooks

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// script writes an executable /bin/sh script and returns its path.
func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "hook.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// waitFile waits until path exists (a run has started).
func waitFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s never appeared", path)
}

// killPidFile kills the process whose pid a hook wrote to path, if any.
func killPidFile(path string) {
	if b, err := os.ReadFile(path); err == nil {
		if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
}

// alive reports whether a process exists.
func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestARunGetsItsInputItsArgumentsAndTheEventWordOnly(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	prog := script(t, `{ echo "event=$ARBOR_EVENT"; echo "args=$*"; echo "dir=$(pwd)"; cat; } > "$1"`)
	dir := t.TempDir()
	r := New(dir, []string{"PATH=/usr/bin:/bin"})
	res := r.Run(Job{Event: "needs_you", Argv: []string{prog, out, "two words"}, Input: []byte(`{"version":1}`), Key: "k"})
	if !res.OK() || res.Program != prog {
		t.Fatalf("result = %+v", res)
	}
	b, _ := os.ReadFile(out)
	real, _ := filepath.EvalSymlinks(dir)
	want := "event=needs_you\nargs=" + out + " two words\ndir=" + real + "\n{\"version\":1}"
	if strings.TrimSpace(string(b)) != want {
		t.Errorf("the hook saw\n%s\nwant\n%s", b, want)
	}
}

func TestAFailureSaysItsExitStatusAndFirstLine(t *testing.T) {
	r := New(t.TempDir(), nil)
	res := r.Run(Job{Event: "finished", Argv: []string{script(t, "echo\necho '  boom  '\necho two\nexit 3")}, Key: "k"})
	if res.OK() || res.Err == nil || res.Err.Error() != "exit status 3" || res.Output != "boom" {
		t.Errorf("result = %+v (err %v)", res, res.Err)
	}
	res = r.Run(Job{Event: "finished", Argv: []string{"/no/such/program"}, Key: "k"})
	if res.Err == nil || !strings.Contains(res.Err.Error(), "could not start") {
		t.Errorf("a missing program: %+v", res)
	}
}

// The limit kills the whole process group: a child the hook left running in
// the background goes too.
func TestTheTimeLimitKillsTheWholeProcessGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child")
	prog := script(t, "sleep 30 &\necho $! > \""+pidFile+"\"\nsleep 30\n")
	r := New(t.TempDir(), nil)
	r.Timeout = 2 * time.Second // long enough for a loaded machine to write the child's pid first
	start := time.Now()
	res := r.Run(Job{Event: "needs_you", Argv: []string{prog}, Key: "k"})
	if res.Err != ErrTimeout {
		t.Fatalf("err = %v, want the time limit", res.Err)
	}
	// The hook sleeps 30 s: a run that ended well before that was cut by the limit.
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("the run took %v", took)
	}
	b, _ := os.ReadFile(pidFile)
	child, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("no child pid: %q", b)
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	deadline := time.Now().Add(3 * time.Second)
	for alive(child) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if alive(child) {
		t.Error("the hook's background child outlived the time limit")
	}
}

// A hook that starts something in the background and exits 0 is done, and
// worked, the moment it exits: its background child (here holding the output
// open, as a plain "cmd &" does) is its own business. Neither the limit nor
// Stop touches it afterwards.
func TestABackgroundChildDoesNotHoldOrFailTheRun(t *testing.T) {
	t.Parallel() // it waits out the time limit below
	pidFile := filepath.Join(t.TempDir(), "child")
	prog := script(t, "sleep 30 &\necho $! > \""+pidFile+"\"\necho started\nexit 0\n")
	r := New(t.TempDir(), nil)
	r.Timeout = 5 * time.Second
	start := time.Now()
	res := r.Run(Job{Event: "needs_you", Argv: []string{prog}, Key: "k"})
	took := time.Since(start)
	b, _ := os.ReadFile(pidFile)
	child, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("no child pid: %q", b)
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	if !res.OK() || res.Output != "started" {
		t.Errorf("result = %+v (err %v)", res, res.Err)
	}
	// The child lives 30 s and the limit is 5 s: waiting for it would hit the limit.
	if took >= r.Timeout {
		t.Errorf("the run took %v: it waited for the background child", took)
	}
	time.Sleep(r.Timeout + 500*time.Millisecond) // past the limit (this test runs in parallel)
	r.Stop()
	if !alive(child) {
		t.Error("the background child was killed after its hook had exited")
	}
}

// allocated is how many bytes this process has allocated so far.
func allocated() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.TotalAlloc
}

// A hook that prints 50 MB ends as usual, keeps only the start of it, and
// costs Arbor neither memory nor disk in proportion.
func TestAHookThatPrintsALotCostsNothingThatGrows(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	r := New(t.TempDir(), nil)
	before := allocated()
	res := r.Run(Job{Event: "needs_you", Argv: []string{script(t, "yes hello | head -c 52428800\n")}, Key: "k"})
	grew := allocated() - before
	if !res.OK() || res.Output != "hello" {
		t.Errorf("result = %+v (err %v)", res, res.Err)
	}
	if grew > 8<<20 {
		t.Errorf("Arbor allocated %d bytes for 50 MB of output", grew)
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("files left in the temp folder: %v", left)
	}
}

// A background child that goes on printing after its hook exited: the run
// is over at once, and the drain that follows grows nothing.
func TestABackgroundChildThatKeepsPrintingCostsNothingThatGrows(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	pidFile := filepath.Join(t.TempDir(), "child")
	prog := script(t, "( while :; do echo 0123456789012345678901234567890123456789; done ) &\necho $! > \""+pidFile+"\"\nexit 0\n")
	r := New(t.TempDir(), nil)
	start := time.Now()
	done := make(chan Result, 1)
	go func() { done <- r.Run(Job{Event: "needs_you", Argv: []string{prog}, Key: "k"}) }()
	// The child prints for ever: a run that waited for it would never end, so
	// watch for that instead of hanging, and kill the child when the test ends.
	var res Result
	select {
	case res = <-done:
	case <-time.After(15 * time.Second):
		killPidFile(pidFile)
		t.Fatal("the run did not end: it waited for the background child")
	}
	if took := time.Since(start); took > 5*time.Second || !res.OK() {
		t.Fatalf("took %v, result %+v", took, res)
	}
	b, _ := os.ReadFile(pidFile)
	child, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("no child pid: %q", b)
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	if r.Lingering() != 1 {
		t.Errorf("lingering = %d, want 1", r.Lingering())
	}
	before := allocated()
	time.Sleep(time.Second) // the child prints all the while
	if grew := allocated() - before; grew > 4<<20 {
		t.Errorf("draining the child allocated %d bytes in a second", grew)
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("files left in the temp folder: %v", left)
	}
	_ = syscall.Kill(child, syscall.SIGKILL)
	deadline := time.Now().Add(3 * time.Second)
	for r.Lingering() != 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if r.Lingering() != 0 {
		t.Error("the drain did not end when the child did")
	}
}

// Past the lingering cap Arbor closes its end at once: a background child
// still writing then gets an error (here it dies of it, as a plain loop does).
func TestPastTheLingeringCapArborClosesItsEnd(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child")
	prog := script(t, "( while :; do echo x; sleep 0.01; done ) &\necho $! > \""+pidFile+"\"\nexit 0\n")
	r := New(t.TempDir(), nil)
	r.MaxLinger = 0
	if res := r.Run(Job{Event: "needs_you", Argv: []string{prog}, Key: "k"}); !res.OK() {
		t.Fatalf("result = %+v", res)
	}
	b, _ := os.ReadFile(pidFile)
	child, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("no child pid: %q", b)
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	if r.Lingering() != 0 {
		t.Errorf("lingering = %d past a cap of 0", r.Lingering())
	}
	deadline := time.Now().Add(3 * time.Second)
	for alive(child) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if alive(child) {
		t.Error("the child kept writing to a pipe Arbor had closed")
	}
}

// slow starts a run that waits until its release file exists, and waits
// until it is running.
func slow(t *testing.T, r *Runner, key string, results chan<- Result) (release func()) {
	t.Helper()
	dir := t.TempDir()
	started, gate := filepath.Join(dir, "started"), filepath.Join(dir, "gate")
	prog := script(t, "touch \""+started+"\"\nwhile [ ! -e \""+gate+"\" ]; do sleep 0.05; done\n")
	go func() { results <- r.Run(Job{Event: "needs_you", Argv: []string{prog}, Key: key}) }()
	waitFile(t, started)
	return func() { _ = os.WriteFile(gate, nil, 0o644) }
}

func TestNoMoreThanMaxRunAtOnceAndNoKeyTwice(t *testing.T) {
	r := New(t.TempDir(), nil)
	r.Max = 2
	results := make(chan Result, 4)
	rel1 := slow(t, r, "a", results)
	// The same event of the same agent while it still runs: dropped.
	if res := r.Run(Job{Event: "needs_you", Argv: []string{"/usr/bin/true"}, Key: "a"}); !res.Dropped || !strings.Contains(res.Why, "still running") {
		t.Errorf("a second run of a running key = %+v", res)
	}
	rel2 := slow(t, r, "b", results)
	// Max are running: a third key is dropped too.
	if res := r.Run(Job{Event: "needs_you", Argv: []string{"/usr/bin/true"}, Key: "c"}); !res.Dropped || !strings.Contains(res.Why, "already running") {
		t.Errorf("a run past the limit = %+v", res)
	}
	rel1()
	rel2()
	for i := 0; i < 2; i++ {
		if res := <-results; !res.OK() {
			t.Errorf("a slow run: %+v", res)
		}
	}
	if res := r.Run(Job{Event: "needs_you", Argv: []string{"/usr/bin/true"}, Key: "a"}); res.Dropped {
		t.Errorf("after the runs ended a run was still dropped: %+v", res)
	}
}

// Arbor quitting stops every hook still running and starts none after.
func TestStopKillsWhatRunsAndRefusesMore(t *testing.T) {
	r := New(t.TempDir(), nil)
	results := make(chan Result, 1)
	_ = slow(t, r, "a", results) // never released: only Stop can end it
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); r.Stop() }()
	select {
	case res := <-results:
		if res.OK() {
			t.Errorf("a run Stop killed says it worked: %+v", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not end the running hook")
	}
	wg.Wait()
	if res := r.Run(Job{Event: "needs_you", Argv: []string{"/usr/bin/true"}, Key: "b"}); !res.Dropped {
		t.Errorf("a run after Stop = %+v", res)
	}
}

func TestCleanEnvLeavesOutTheAIKeys(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	t.Setenv("ARBOR_HOOK_TEST_KEEP", "yes")
	env := strings.Join(CleanEnv(), "\n")
	if strings.Contains(env, "ANTHROPIC_API_KEY") || !strings.Contains(env, "ARBOR_HOOK_TEST_KEEP=yes") {
		t.Errorf("env = %s", env)
	}
}

func TestAHookRunsInASessionAndGroupOfItsOwn(t *testing.T) {
	dir := t.TempDir()
	pidFile, gate := filepath.Join(dir, "pid"), filepath.Join(dir, "gate")
	prog := script(t, "echo $$ > \""+pidFile+"\"\nwhile [ ! -e \""+gate+"\" ]; do sleep 0.05; done\n")
	r := New(t.TempDir(), []string{"PATH=/usr/bin:/bin"})
	done := make(chan Result, 1)
	go func() { done <- r.Run(Job{Event: "needs_you", Argv: []string{prog}, Key: "k"}) }()
	waitFile(t, pidFile)
	var pid int
	for deadline := time.Now().Add(5 * time.Second); pid == 0 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	sid, sidErr := unix.Getsid(pid)
	pgid, pgErr := syscall.Getpgid(pid)
	oursSid, _ := unix.Getsid(0)
	oursPgid, _ := syscall.Getpgid(0)
	_ = os.WriteFile(gate, nil, 0o644)
	if res := <-done; !res.OK() {
		t.Fatalf("result = %+v (err %v)", res, res.Err)
	}
	if sidErr != nil || pgErr != nil || sid != pid || pgid != pid {
		t.Errorf("the hook %d leads session %d (%v) and group %d (%v), want both its own", pid, sid, sidErr, pgid, pgErr)
	}
	if sid == oursSid || pgid == oursPgid {
		t.Errorf("the hook shares our session %d or group %d", oursSid, oursPgid)
	}
}

func TestTheLimitKillsTheWholeGroupEvenWhenItIgnoresSIGTERM(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child")
	prog := script(t, "trap '' TERM\n( trap '' TERM; exec sleep 30 ) &\necho $! > \""+pidFile+"\"\nwhile :; do sleep 1; done\n")
	r := New(t.TempDir(), nil)
	r.Timeout = 2 * time.Second
	res := r.Run(Job{Event: "needs_you", Argv: []string{prog}, Key: "k"})
	if res.Err != ErrTimeout {
		t.Fatalf("err = %v, want the time limit", res.Err)
	}
	b, _ := os.ReadFile(pidFile)
	child, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("no child pid: %q", b)
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	deadline := time.Now().Add(3 * time.Second)
	for alive(child) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if alive(child) {
		t.Error("a child that ignores SIGTERM outlived the time limit")
	}
}

func TestTheEnvironmentIsTheRunnersPlusTheEventWordAndStdinEnds(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	prog := script(t, "{ env | sort; echo ---; cat | wc -c; } > \""+out+"\"\n")
	r := New(t.TempDir(), []string{"PATH=/usr/bin:/bin", "KEEP_ME=yes"})
	if res := r.Run(Job{Event: "blocked", Argv: []string{prog}, Input: []byte("abc"), Key: "k"}); !res.OK() {
		t.Fatalf("result = %+v (err %v)", res, res.Err)
	}
	b, _ := os.ReadFile(out)
	text := string(b)
	for _, want := range []string{"ARBOR_EVENT=blocked\n", "KEEP_ME=yes\n", "PATH=/usr/bin:/bin\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("the hook's environment lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "HOME=") {
		t.Errorf("the hook got variables the runner did not give it:\n%s", text)
	}
	if !strings.HasSuffix(strings.TrimSpace(text), "3") {
		t.Errorf("stdin was not the 3 bytes then the end of input:\n%s", text)
	}
}

func TestAProgramKilledByASignalIsAFailure(t *testing.T) {
	r := New(t.TempDir(), []string{"PATH=/usr/bin:/bin"})
	res := r.Run(Job{Event: "finished", Argv: []string{script(t, "kill -9 $$\n")}, Key: "k"})
	if res.OK() || res.Err == nil || !strings.HasPrefix(res.Err.Error(), "ended by a signal") {
		t.Errorf("a program killed by a signal: %+v (err %v)", res, res.Err)
	}
}

func TestOnlyTheFirstFourKiBOfAFirstLineIsKept(t *testing.T) {
	r := New(t.TempDir(), []string{"PATH=/usr/bin:/bin"})
	res := r.Run(Job{Event: "finished", Argv: []string{script(t, "head -c 6000 /dev/zero | tr '\\0' x; echo\n")}, Key: "k"})
	if !res.OK() || len(res.Output) != maxOutput {
		t.Errorf("kept %d bytes of the first line, want %d: %+v", len(res.Output), maxOutput, res)
	}
}
