package review

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
)

func codexThatStartsAChild(t *testing.T, h *fakeHost) (childFile string) {
	t.Helper()
	dir := t.TempDir()
	childFile = filepath.Join(dir, "child")
	bin := filepath.Join(dir, "codex")
	script := "#!/bin/sh\n(trap '' TERM; exec sleep 300) &\n" +
		"echo $! > " + childFile + ".tmp\nmv " + childFile + ".tmp " + childFile + "\nwait\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	h.deps.Codex = func() *codexcli.Client { c := codexcli.New(); c.Bin = bin; return c }
	return childFile
}

func TestCancellingACodexReviewEndsTheProgramAndItsChild(t *testing.T) {
	for _, k := range []string{"x", "esc", "q"} {
		h := newHost()
		childFile := codexThatStartsAChild(t, h)
		rv := pickerOn(h, newReviewRepo(t), codexRole("gpt-x"))
		cmd, _ := rv.HandleKey(h, key("enter"))
		if cmd == nil || rv.Phase != Running {
			t.Fatalf("%s: the review did not start: %q", k, h.notice)
		}
		finished := make(chan struct{})
		go func() { cmd(); close(finished) }()
		var child int
		deadline := time.Now().Add(10 * time.Second)
		for child == 0 && time.Now().Before(deadline) {
			if data, err := os.ReadFile(childFile); err == nil {
				child, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			} else {
				time.Sleep(5 * time.Millisecond)
			}
		}
		if child == 0 {
			t.Fatalf("%s: the stand-in never started its child", k)
		}
		t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
		if _, closed := rv.HandleKey(h, key(k)); !closed {
			t.Fatalf("%s did not cancel the review", k)
		}
		<-finished
		gone := false
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if errors.Is(syscall.Kill(child, 0), syscall.ESRCH) {
				gone = true
				break
			}
		}
		if !gone {
			t.Errorf("%s: the child of the cancelled codex review is still running (pid %d)", k, child)
		}
	}
}
