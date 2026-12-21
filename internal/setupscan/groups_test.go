package setupscan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// readPid waits for a pid file and reads it.
func readPid(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, err := os.ReadFile(path)
		if err == nil && strings.HasSuffix(string(data), "\n") {
			pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
			if err != nil {
				t.Fatal(err)
			}
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatalf("no pid in %s", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitGone waits until pid has ended, and kills it and fails when it does not.
func waitGone(t *testing.T, pid int, what string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Errorf("%s (%d) is still running", what, pid)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// An interrupt ends what the scan started: a hanging program and its child
// are killed by EndStarted (the terminal's Ctrl-C does not reach their
// group), and nothing new starts afterwards.
func TestEndStartedEndsAHangingProgramAndItsChild(t *testing.T) {
	t.Cleanup(func() {
		started.mu.Lock()
		started.ended = false
		started.mu.Unlock()
	})
	dir := t.TempDir()
	self, child := filepath.Join(dir, "self"), filepath.Join(dir, "child")
	done := make(chan error, 1)
	go func() {
		_, err := runShort(context.Background(), "/bin/sh", "-c", "echo $$ > "+self+"; sleep 300 & echo $! > "+child+"; wait")
		done <- err
	}()
	selfPid, childPid := readPid(t, self), readPid(t, child)
	EndStarted()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the hanging program did not end")
	}
	waitGone(t, selfPid, "the hanging program")
	waitGone(t, childPid, "its child")
	marker := filepath.Join(dir, "later")
	if _, err := runShort(context.Background(), "/bin/sh", "-c", "touch "+marker); !errors.Is(err, errEnded) {
		t.Errorf("a program after EndStarted: %v, want errEnded", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("a program started after EndStarted")
	}
}

// A version check that printed its version and ended well, but left a child
// holding its output open, counts as answered; the child is ended.
func TestAnAnswerWithAChildHoldingTheOutputCounts(t *testing.T) {
	child := filepath.Join(t.TempDir(), "child")
	start := time.Now()
	out, err := runShort(context.Background(), "/bin/sh", "-c", "echo 'tool 1.2'; sleep 300 & echo $! > "+child)
	if err != nil || strings.TrimSpace(out) != "tool 1.2" {
		t.Errorf("runShort = %q, %v; want its version and no error", out, err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %s", took)
	}
	waitGone(t, readPid(t, child), "the child holding the output")
}
