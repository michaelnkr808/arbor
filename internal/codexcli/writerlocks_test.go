package codexcli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/openfiles"
)

func TestOnlyTheAgentsOwnProcessTellsWhichThreadsAreOpen(t *testing.T) {
	home := t.TempDir()
	locks := filepath.Join(home, "thread-writer-locks")
	mine, theirs := v7ID(time.Now(), 1), v7ID(time.Now(), 2)
	lock := func(id string) string { return filepath.Join(locks, id+".lock") }
	procs := []openfiles.Proc{
		{PID: 101, PPID: 100, Open: []string{lock(mine), filepath.Join(locks, ".coordination.lock"), filepath.Join(home, "other", theirs+".lock"), filepath.Join(home, "logs_2.sqlite")}},
		{PID: 201, PPID: 200, Open: []string{lock(theirs)}},
	}
	for _, pid := range []int{100, 101} {
		if got := OpenThreads(procs, home, pid, 0); !slices.Equal(got, []string{mine}) {
			t.Errorf("pid %d: %+v", pid, got)
		}
	}
	if got := OpenThreads(procs, home, 1, 0); len(got) != 0 {
		t.Errorf("no process of its own: %+v", got)
	}
	daemon := []openfiles.Proc{{PID: 101, PPID: 100}, {PID: 102, PPID: 101, Open: []string{lock(theirs)}}, {PID: 900, PPID: 1, Open: []string{lock(mine)}}}
	if got := OpenThreads(daemon, home, 100, 101); len(got) != 0 {
		t.Errorf("a background server's threads were taken for its own: %+v", got)
	}
}

func TestOnScreenLeavesOutCodexsOwnThreadsAndNeverPicksOneOfTwo(t *testing.T) {
	home := t.TempDir()
	day := time.Date(2026, 12, 13, 16, 49, 31, 0, time.UTC)
	own, sub, next, far := v7ID(day, 1), v7ID(day, 2), v7ID(day, 3), v7ID(day, 4)
	const person = `"originator":"codex-tui","source":"cli","timestamp":"2026-12-13T16:49:31Z"`
	dayFile(t, home, day, own, `"cwd":"/w/proj",`+person)
	dayFile(t, home, day, next, `"cwd":"/w/proj",`+person)
	dayFile(t, home, day, far, `"cwd":"/w/else",`+person)
	dayFile(t, home, day, sub, `"cwd":"/w/proj","parent_thread_id":"`+own+`",`+person)
	for name, c := range map[string]struct {
		open    []string
		id      string
		refused bool
	}{
		"nothing read":              {nil, own, false},
		"its own":                   {[]string{own}, own, false},
		"its own and a sub-agent's": {[]string{own, sub}, own, false},
		"a sub-agent's alone":       {[]string{sub}, own, false},
		"another alone":             {[]string{next}, next, false},
		"its own and another":       {[]string{own, next}, "", true},
		"two others":                {[]string{next, far}, "", true},
		"one of another folder":     {[]string{far}, "", true},
		"one with no message":       {[]string{v7ID(day, 9)}, "", true},
	} {
		if id, why := OnScreen(home, "/w/proj", own, c.open); id != c.id || (why != "") != c.refused {
			t.Errorf("%s: %q %q", name, id, why)
		}
	}
}

func TestStandInCodexHoldsItsLock(t *testing.T) {
	if os.Getenv("ARBOR_TEST_HOLDS_LOCK") == "" {
		t.Skip("run by TestARunningCodexIsSeenHoldingItsLock")
	}
	fmt.Println("holding")
	_, _ = io.ReadAll(os.Stdin)
}

func TestARunningCodexIsSeenHoldingItsLock(t *testing.T) {
	if _, err := exec.LookPath("lsof"); err != nil {
		if _, err := os.Stat("/proc/self/fd"); err != nil {
			t.Skip("neither lsof nor /proc here")
		}
	}
	home, id := t.TempDir(), v7ID(time.Now(), 5)
	path := filepath.Join(home, "thread-writer-locks", id+".lock")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	lock, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	codex := filepath.Join(t.TempDir(), "codex-aarch64-apple-darwin")
	if err := os.WriteFile(codex, program, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(codex, "-test.run=^TestStandInCodexHoldsItsLock$")
	cmd.Env, cmd.ExtraFiles = append(os.Environ(), "ARBOR_TEST_HOLDS_LOCK=1"), []*os.File{lock}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = in.Close()
		_, _ = io.Copy(io.Discard, out)
		_ = cmd.Wait()
	}()
	if _, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []int{cmd.Process.Pid, os.Getpid()} {
		procs, err := Processes(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got := OpenThreads(procs, home, pid); !slices.Equal(got, []string{id}) {
			t.Errorf("by pid %d: %+v", pid, got)
		}
	}
}
