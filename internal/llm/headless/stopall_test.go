package headless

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

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/procgroup"
)

func TestQuittingEndsARunningClaudeAndItsChild(t *testing.T) {
	t.Cleanup(procgroup.ReopenForTest)
	f := newFake(t, initOK)
	t.Setenv("FAKE_MODE", "hang")
	events := f.p.Stream(context.Background(), llm.Request{System: "x", Conversation: userConv("hi")})
	pidFile := filepath.Join(f.dir, "child.pid")
	var child int
	for deadline := time.Now().Add(10 * time.Second); child == 0 && time.Now().Before(deadline); {
		if data, err := os.ReadFile(pidFile); err == nil {
			child, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		} else {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if child == 0 {
		t.Fatal("the stand-in never started its child")
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	procgroup.StopAll()
	collect(t, events)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if errors.Is(syscall.Kill(child, 0), syscall.ESRCH) {
			return
		}
	}
	t.Errorf("the child of claude is still running (pid %d)", child)
}
