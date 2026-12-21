package setupscan

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// The programs the scan starts (ps, lsof, the --version checks) each run in a
// process group of their own, so a cancel or a timeout ends a wrapper's
// children with it. A terminal's Ctrl-C reaches only its own foreground
// group, so it no longer reaches them: the interrupt handlers that end Arbor
// call EndStarted first, and nothing the scan started is left running.

// started is every process group the scan started that still runs, by its
// leader's pid; ended says EndStarted ran, and no new one may start.
var started = struct {
	mu     sync.Mutex
	groups map[int]bool
	ended  bool
}{groups: map[int]bool{}}

// errEnded is a program's error when EndStarted already ran.
var errEnded = errors.New("Arbor is quitting: nothing more is started")

// groupCommand is exec.CommandContext with the program in a process group
// of its own: when ctx ends the whole group is killed, so a wrapper's
// children (a shim's claude, a script's sleep) end with it and none is left
// running after the scan was given up on. Run it with runGroup.
func groupCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	// A child that kept the output pipe open must not keep the read going.
	cmd.WaitDelay = time.Second
	return cmd
}

// runGroup runs a groupCommand and returns what it printed on its output
// (and its errors too when combined). While it runs, its group is in
// started, so EndStarted can end it. A program that ended well but left a
// child holding its output open counts as having answered (what it printed
// is kept), and that child is ended with the group.
func runGroup(cmd *exec.Cmd, combined bool) ([]byte, error) {
	var out bytes.Buffer
	cmd.Stdout = &out
	if combined {
		cmd.Stderr = &out
	}
	started.mu.Lock()
	if started.ended {
		started.mu.Unlock()
		return nil, errEnded
	}
	if err := cmd.Start(); err != nil {
		started.mu.Unlock()
		return nil, err
	}
	pid := cmd.Process.Pid
	started.groups[pid] = true
	started.mu.Unlock()

	err := cmd.Wait()

	started.mu.Lock()
	delete(started.groups, pid)
	if errors.Is(err, exec.ErrWaitDelay) {
		// The leader exited well; a member still holds the pipe, so the
		// group (and its id) still exists: end it.
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		err = nil
	}
	started.mu.Unlock()
	return out.Bytes(), err
}

// EndStarted kills every process group the scan started that still runs,
// and lets no new one start. For an interrupt that is about to end Arbor:
// call it right before the exit.
func EndStarted() {
	started.mu.Lock()
	defer started.mu.Unlock()
	started.ended = true
	for pid := range started.groups {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}
