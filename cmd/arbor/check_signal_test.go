package main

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
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/outsidecheck"
)

func TestInterruptingArborCheckEndsCodexAndItsChild(t *testing.T) {
	dir := t.TempDir()
	childFile := filepath.Join(dir, "child")
	bin := filepath.Join(dir, "codex")
	script := "#!/bin/sh\n(trap '' TERM; exec sleep 300) &\n" +
		"echo $! > " + childFile + ".tmp\nmv " + childFile + ".tmp " + childFile + "\nwait\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r := newCheckRig(t, keys.DefaultSettings())
	r.ops.Codex = func() outsidecheck.Codex {
		c := codexcli.New()
		c.Bin = bin
		return c
	}
	ended := make(chan int, 1)
	go func() {
		code, _, _ := r.run("12")
		ended <- code
	}()
	var child int
	for deadline := time.Now().Add(15 * time.Second); child == 0 && time.Now().Before(deadline); {
		if data, err := os.ReadFile(childFile); err == nil {
			child, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		} else {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if child == 0 {
		t.Fatal("the stand-in codex never started its child")
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(15 * time.Second):
		t.Fatal("arbor check did not stop on SIGINT")
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if errors.Is(syscall.Kill(child, 0), syscall.ESRCH) {
			return
		}
	}
	t.Errorf("the child of codex is still running (pid %d)", child)
}
