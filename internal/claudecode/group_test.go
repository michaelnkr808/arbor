package claudecode

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/procgroup"
)

const wrapperWithChild = "#!/bin/sh\n" +
	"(trap '' TERM; exec sleep 300 3>\"$STAND_IN_DIR/alive\") &\n" +
	"echo $! > \"$STAND_IN_DIR/pid\"\n" +
	"wait\n"

type wrapperStandIn struct {
	*Client
	child int
	alive *os.File
}

func newWrapperStandIn(t *testing.T) *wrapperStandIn {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"pid", "alive"} {
		if err := syscall.Mkfifo(filepath.Join(dir, name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(wrapperWithChild), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STAND_IN_DIR", dir)
	c := New()
	c.Bin = bin
	c.Timeout = 30 * time.Second
	return &wrapperStandIn{Client: c}
}

type runningCall struct {
	done chan struct{}
	err  error
}

func (s *wrapperStandIn) begin(call func(context.Context) error, ctx context.Context) *runningCall {
	r := &runningCall{done: make(chan struct{})}
	go func() {
		r.err = call(ctx)
		close(r.done)
	}()
	return r
}

func openFifo(t *testing.T, path, what string, r *runningCall) *os.File {
	t.Helper()
	opened := make(chan *os.File, 1)
	go func() {
		f, err := os.Open(path)
		if err != nil {
			f = nil
		}
		opened <- f
	}()
	giveUp := func(why string) {
		if w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
		t.Fatalf("%s: %s", what, why)
	}
	select {
	case f := <-opened:
		if f == nil {
			t.Fatalf("%s: the pipe could not be opened", what)
		}
		return f
	case <-r.done:
		giveUp("the call ended before the stand-in started its child")
	case <-time.After(30 * time.Second):
		giveUp("the stand-in did not start its child within 30 seconds")
	}
	return nil
}

func (s *wrapperStandIn) waitForChild(t *testing.T, r *runningCall) {
	t.Helper()
	dir := os.Getenv("STAND_IN_DIR")
	pidFile := openFifo(t, filepath.Join(dir, "pid"), "waiting for the child's pid", r)
	data, err := io.ReadAll(pidFile)
	pidFile.Close()
	if err != nil {
		t.Fatal(err)
	}
	s.child, err = strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || s.child <= 0 {
		t.Fatalf("the stand-in wrote %q as its child's pid", data)
	}
	t.Cleanup(func() { _ = syscall.Kill(s.child, syscall.SIGKILL) })
	s.alive = openFifo(t, filepath.Join(dir, "alive"), "waiting for the child to hold its pipe", r)
	t.Cleanup(func() { s.alive.Close() })
}

func (s *wrapperStandIn) waitGone(t *testing.T, what string) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, s.alive)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: process %d is still running", what, s.child)
	}
}

func TestCancelEndsTheChildrenOfClaudeToo(t *testing.T) {
	for name, call := range map[string]func(*Client, context.Context) error{
		"list":    func(c *Client, ctx context.Context) error { _, err := c.List(ctx, ListOptions{}); return err },
		"version": func(c *Client, ctx context.Context) error { _, err := c.Version(ctx); return err },
	} {
		t.Run(name, func(t *testing.T) {
			s := newWrapperStandIn(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := s.begin(func(ctx context.Context) error { return call(s.Client, ctx) }, ctx)
			s.waitForChild(t, r)
			cancel()
			<-r.done
			s.waitGone(t, "after a cancel")
		})
	}
}

func TestTimeLimitEndsTheChildrenOfClaudeToo(t *testing.T) {
	s := newWrapperStandIn(t)
	s.Timeout = 5 * time.Second
	r := s.begin(func(ctx context.Context) error { _, err := s.List(ctx, ListOptions{}); return err }, context.Background())
	s.waitForChild(t, r)
	<-r.done
	err := r.err
	var e *Error
	if !errors.As(err, &e) || !e.TimedOut {
		t.Fatalf("err = %v, want a timeout", err)
	}
	s.waitGone(t, "after the time limit")
}

func TestStopAllEndsRunningClaudeAndItsChildren(t *testing.T) {
	t.Cleanup(procgroup.ReopenForTest)
	s := newWrapperStandIn(t)
	r := s.begin(func(ctx context.Context) error { _, err := s.List(ctx, ListOptions{}); return err }, context.Background())
	s.waitForChild(t, r)
	procgroup.StopAll()
	s.waitGone(t, "after StopAll")
	<-r.done
	if r.err == nil {
		t.Error("the call ended without an error after StopAll")
	}
	if _, err := s.List(context.Background(), ListOptions{}); err == nil {
		t.Error("a claude call started after StopAll")
	}
}
