package setupscan

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// A scan given up on (its context cancelled) starts no program any more, and
// one still running is stopped: the first-run offer relies on it.
func TestRealContextStartsNothingOnceCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	sys := RealContext(ctx, t.TempDir(), t.TempDir())

	// A running program is stopped when the context ends.
	start := time.Now()
	time.AfterFunc(100*time.Millisecond, cancel)
	if _, err := sys.Run("/bin/sleep", "5"); err == nil {
		t.Error("a cancelled sleep reported success")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the cancelled sleep ran on for %s", took)
	}

	// Afterwards nothing new starts.
	marker := filepath.Join(t.TempDir(), "started")
	if _, err := sys.Run("/bin/sh", "-c", "touch "+marker); err == nil {
		t.Error("Run after the cancel reported success")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("Run after the cancel started the program: %v", err)
	}
	if _, err := sys.LookPath("sh"); err == nil {
		t.Error("LookPath after the cancel reported success")
	}
	if procs, err := sys.Procs(); err == nil {
		t.Errorf("Procs after the cancel read %d processes", len(procs))
	}
	if _, err := sys.Cwd(os.Getpid()); err == nil {
		t.Error("Cwd after the cancel reported success")
	}
	if _, err := sys.Argv(os.Getpid()); err == nil {
		t.Error("Argv after the cancel reported success")
	}
	if _, _, _, err := sys.Tmux.ServerStartNotes(context.Background()); err == nil {
		t.Error("the tmux read after the cancel reported success")
	}
}

// blockingTmux waits until its read's context ends.
type blockingTmux struct{}

func (blockingTmux) ServerStartNotes(ctx context.Context) (string, bool, []string, error) {
	<-ctx.Done()
	return "", false, nil, ctx.Err()
}

func (blockingTmux) PaneOwnerInfo(ctx context.Context) (map[int]tmuxdesk.PaneOwner, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// A tmux read under way ends when the scan's context does, although the
// caller's own context is still open.
func TestCtxTmuxEndsWithTheScan(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	r := ctxTmux{ctx: ctx, t: blockingTmux{}}
	time.AfterFunc(50*time.Millisecond, cancel)
	done := make(chan error, 1)
	go func() {
		_, err := r.PaneOwnerInfo(context.Background())
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("the read ended without an error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the tmux read did not end with the scan's context")
	}
}

// A cancelled program's own children end with it: the whole process group
// is killed (a wrapper's sleep, a shim's claude).
func TestCancelEndsTheProgramsChildren(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	pidFile := filepath.Join(t.TempDir(), "child")
	time.AfterFunc(300*time.Millisecond, cancel)
	start := time.Now()
	_, _ = runShort(ctx, "/bin/sh", "-c", "sleep 30 & echo $! > "+pidFile+"; wait")
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the cancelled program ran on for %s", took)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("the child sleep %d is still running after the cancel", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
