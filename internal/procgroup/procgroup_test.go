package procgroup

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func startStandIn(t *testing.T) (*exec.Cmd, func(), int) {
	t.Helper()
	dir := t.TempDir()
	child := filepath.Join(dir, "child")
	script := "#!/bin/sh\n(trap '' TERM; exec sleep 300) &\necho $! > " + child + ".tmp\nmv " + child + ".tmp " + child + "\nwait\n"
	bin := filepath.Join(dir, "prog")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin)
	Own(cmd)
	end, err := Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	for deadline := time.Now().Add(10 * time.Second); pid == 0 && time.Now().Before(deadline); {
		if data, err := os.ReadFile(child); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		} else {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if pid == 0 {
		t.Fatal("the stand-in never started its child")
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	return cmd, end, pid
}

func gone(t *testing.T, pid int) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return
		}
	}
	t.Fatalf("process %d is still running", pid)
}

func TestStopAllEndsTheGroupAndRefusesNewRuns(t *testing.T) {
	t.Cleanup(ReopenForTest)
	cmd, end, child := startStandIn(t)
	waited := make(chan struct{})
	go func() { _ = cmd.Wait(); end(); close(waited) }()
	StopAll()
	gone(t, child)
	<-waited
	if _, err := Start(exec.Command("true")); !errors.Is(err, ErrStopped) {
		t.Errorf("a run started after StopAll: %v", err)
	}
	ReopenForTest()
	end2, err := Start(exec.Command("true"))
	if err != nil {
		t.Fatalf("Start after ReopenForTest: %v", err)
	}
	end2()
}
