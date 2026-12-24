package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	interruptedHome = "ARBOR_TEST_INTERRUPTED_HOME"
	interruptedPath = "ARBOR_TEST_INTERRUPTED_PATH"
	interruptedRun  = "ARBOR_TEST_INTERRUPTED_RUN"
)

func TestInterruptedRole(t *testing.T) {
	home := os.Getenv(interruptedHome)
	if home == "" {
		t.Skip("run by TestAnInterruptedCommandEndsItsLoginShellAndGoesNoFurther")
	}
	nothingKnown(t)
	t.Setenv("PATH", os.Getenv(interruptedPath))
	killSelf = func(sig syscall.Signal) {
		time.AfterFunc(100*time.Millisecond, func() { _ = syscall.Kill(os.Getpid(), sig) })
	}
	switch os.Getenv(interruptedRun) {
	case "list":
		os.Exit(runList(nil, home, os.Stdout, os.Stderr))
	case "report":
		os.Exit(runReport(nil, home, os.Stdout, os.Stderr))
	case "repair":
		_ = repairPath([]string{"tmux", "claude"})
		fmt.Println("the code after the repair ran")
		time.Sleep(time.Second)
	}
}

func waitGone(pid int) bool {
	for range 150 {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func TestAnInterruptedCommandEndsItsLoginShellAndGoesNoFurther(t *testing.T) {
	for _, c := range []struct {
		run string
		sig syscall.Signal
	}{{"list", syscall.SIGINT}, {"list", syscall.SIGTERM}, {"list", syscall.SIGHUP}, {"report", syscall.SIGINT}, {"report", syscall.SIGTERM}, {"repair", syscall.SIGINT}, {"repair", syscall.SIGHUP}} {
		sig := c.sig
		t.Run(c.run+" "+sig.String(), func(t *testing.T) {
			home := noClaudeRig(t, "codex", oneCodexTmux)
			dir := t.TempDir()
			pids := filepath.Join(dir, "pids")
			t.Setenv("SHELL", answeringShell(t, dir, "sleep 120 &\necho $$ $! > "+pids+".new\nmv "+pids+".new "+pids+"\nsleep 120"))
			cmd := exec.Command(os.Args[0], "-test.run=^TestInterruptedRole$")
			cmd.Env = append(os.Environ(), interruptedHome+"="+home, interruptedPath+"="+os.Getenv("PATH"), interruptedRun+"="+c.run)
			var said bytes.Buffer
			cmd.Stdout, cmd.Stderr = &said, &said
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = cmd.Process.Kill() })
			var started []int
			for range 200 {
				if data, err := os.ReadFile(pids); err == nil {
					for _, f := range strings.Fields(string(data)) {
						pid, err := strconv.Atoi(f)
						if err != nil || pid <= 1 {
							t.Fatalf("%q", data)
						}
						started = append(started, pid)
					}
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			if len(started) != 2 {
				t.Fatal("the login shell never started")
			}
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			err := cmd.Wait()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || !exit.Sys().(syscall.WaitStatus).Signaled() || exit.Sys().(syscall.WaitStatus).Signal() != sig {
				t.Errorf("arbor list ended with %v, want it ended by %v", err, sig)
			}
			if said.Len() != 0 {
				t.Errorf("it went on after the signal: %s", said.String())
			}
			for _, pid := range started {
				if !waitGone(pid) {
					t.Errorf("process %d of the login shell is still running", pid)
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
			if n := shellStarts(t); n != 1 {
				t.Errorf("the login shell was started %d times", n)
			}
			if _, err := os.Stat(filepath.Join(home, shellAnswerFile)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("an answer that never came was kept: %v", err)
			}
		})
	}
}

func TestEndingArborEndsARunningLoginShell(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	shell := answeringShell(t, dir, "echo $$ > "+pidFile+".new\nmv "+pidFile+".new "+pidFile+"\nsleep 120")
	var set loginShellSet
	done := make(chan struct{})
	ctx, left, err := set.enter(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(done)
		defer left()
		_, _ = askLoginShell(ctx, shell, "-ilc", "true")
	}()
	for range 200 {
		if _, err := os.Stat(pidFile); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	set.end()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the end did not wait for the login shell")
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	if pid <= 1 || !waitGone(pid) {
		t.Errorf("the login shell %d is still running", pid)
	}
	if _, _, err := set.enter(t.Context()); err == nil {
		t.Error("a login shell could start after the end")
	}
}
