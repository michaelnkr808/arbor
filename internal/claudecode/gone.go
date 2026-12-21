package claudecode

import (
	"errors"
	"syscall"
)

// PIDGone reports whether no process has pid now: kill with signal 0 answers
// ESRCH. Any other answer is a process that exists: nil (one Arbor may
// signal) or EPERM (one of another user). A pid reused by a new process is
// not gone either. pid 1 and below are never called gone.
func PIDGone(pid int) bool { return PIDGoneBy(pid, syscall.Kill) }

// PIDGoneBy is PIDGone asking kill (syscall.Kill, or a stand-in in tests).
func PIDGoneBy(pid int, kill func(int, syscall.Signal) error) bool {
	return pid > 1 && errors.Is(kill(pid, 0), syscall.ESRCH)
}
