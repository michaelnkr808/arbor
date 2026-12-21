package claudecode

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
)

// Only ESRCH is gone: a process of another user (EPERM) and one Arbor may
// signal (nil) exist.
func TestPIDGoneBy(t *testing.T) {
	for _, c := range []struct {
		pid  int
		err  error
		gone bool
	}{
		{500, syscall.ESRCH, true},
		{500, nil, false},
		{500, syscall.EPERM, false},
		{1, syscall.ESRCH, false},
		{0, syscall.ESRCH, false},
	} {
		got := PIDGoneBy(c.pid, func(int, syscall.Signal) error { return c.err })
		if got != c.gone {
			t.Errorf("pid %d, kill answers %v: gone %v, want %v", c.pid, c.err, got, c.gone)
		}
	}
}

// The real look: this process exists, a child that was waited for is gone.
func TestPIDGoneReal(t *testing.T) {
	if PIDGone(os.Getpid()) {
		t.Error("this process is called gone")
	}
	cmd := exec.Command("/bin/sh", "-c", "exit 0")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if !PIDGone(cmd.Process.Pid) {
		t.Errorf("an ended, waited-for child (%d) is not called gone", cmd.Process.Pid)
	}
}
