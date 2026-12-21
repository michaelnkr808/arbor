package codexcli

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

	"github.com/michaelnkr808/arbor/internal/procgroup"
)

const standInWithChild = "#!/bin/sh\n" +
	"(trap '' TERM; exec sleep 300) &\n" +
	"echo $! > \"$STAND_IN_DIR/child.tmp\"\n" +
	"mv \"$STAND_IN_DIR/child.tmp\" \"$STAND_IN_DIR/child\"\n" +
	"wait\n"

type standIn struct {
	*Client
	dir string
}

func newStandIn(t *testing.T) *standIn {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "codex")
	if err := os.WriteFile(bin, []byte(standInWithChild), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STAND_IN_DIR", dir)
	c := New()
	c.Bin = bin
	c.Timeout = 30 * time.Second
	c.QuickTimeout = 30 * time.Second
	s := &standIn{Client: c, dir: dir}
	t.Cleanup(func() {
		if pid := s.childPID(); pid > 0 {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	return s
}

func (s *standIn) childPID() int {
	data, err := os.ReadFile(filepath.Join(s.dir, "child"))
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return pid
}

func (s *standIn) waitForChild(t *testing.T) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if pid := s.childPID(); pid > 0 {
			return pid
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the stand-in never started its child")
	return 0
}

func waitGone(t *testing.T, pid int, what string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s: process %d is still running", what, pid)
}

func TestCancelEndsTheChildrenOfCodexToo(t *testing.T) {
	for name, call := range map[string]func(*Client, context.Context) error{
		"exec": func(c *Client, ctx context.Context) error {
			_, err := c.Exec(ctx, ExecOptions{Prompt: "hi"})
			return err
		},
		"review": func(c *Client, ctx context.Context) error {
			_, err := c.Review(ctx, ReviewOptions{Base: "main"})
			return err
		},
		"limits": func(c *Client, ctx context.Context) error { _, err := c.Limits(ctx); return err },
	} {
		t.Run(name, func(t *testing.T) {
			s := newStandIn(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ended := make(chan error, 1)
			go func() { ended <- call(s.Client, ctx) }()
			child := s.waitForChild(t)
			cancel()
			<-ended
			waitGone(t, child, "after a cancel")
		})
	}
}

func TestTimeLimitEndsTheChildrenOfCodexToo(t *testing.T) {
	for attempt := 0; attempt < 5; attempt++ {
		s := newStandIn(t)
		s.Timeout = 2 * time.Second
		_, err := s.Exec(context.Background(), ExecOptions{Prompt: "hi"})
		var e *Error
		if !errors.As(err, &e) || !e.TimedOut {
			t.Fatalf("err = %v, want a timeout", err)
		}
		if child := s.childPID(); child > 0 {
			waitGone(t, child, "after the time limit")
			return
		}
	}
	t.Fatal("the stand-in never started its child before the time limit, in five tries")
}

func TestStopAllEndsRunningCodexAndItsChildren(t *testing.T) {
	t.Cleanup(procgroup.ReopenForTest)
	s := newStandIn(t)
	ended := make(chan error, 1)
	go func() {
		_, err := s.Review(context.Background(), ReviewOptions{Base: "main"})
		ended <- err
	}()
	child := s.waitForChild(t)
	procgroup.StopAll()
	waitGone(t, child, "after StopAll")
	if err := <-ended; err == nil {
		t.Error("the review ended without an error after StopAll")
	}
	if _, err := s.Exec(context.Background(), ExecOptions{Prompt: "hi"}); err == nil {
		t.Error("a codex run started after StopAll")
	}
}

func TestACodexThatExitsNormallyLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "codex")
	script := "#!/bin/sh\n(trap '' TERM; exec sleep 300) >/dev/null 2>&1 &\n" +
		"echo $! > \"$STAND_IN_DIR/child\"\n" +
		"echo '{\"type\":\"thread.started\",\"thread_id\":\"t1\"}'\n" +
		"echo '{\"type\":\"item.completed\",\"item\":{\"id\":\"i\",\"type\":\"agent_message\",\"text\":\"ok\"}}'\n" +
		"echo '{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}'\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STAND_IN_DIR", dir)
	c := New()
	c.Bin = bin
	s := &standIn{Client: c, dir: dir}
	t.Cleanup(func() {
		if pid := s.childPID(); pid > 0 {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	if _, err := c.Exec(context.Background(), ExecOptions{Prompt: "hi"}); err != nil {
		t.Fatal(err)
	}
	waitGone(t, s.childPID(), "after codex exited normally")
}
