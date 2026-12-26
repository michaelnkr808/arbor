// Package procgroup keeps the list of programs Arbor started in a process
// group of their own (Codex, Claude Code, a custom checker), so that quitting
// Arbor ends every one of them and everything each started.
//
// The idea in plain words: a program in its own group is not reached by the
// terminal's Ctrl-C or hangup, so Arbor has to end it itself. Every such
// program is started through Start, which records it; StopAll, called when
// Arbor quits, ends every recorded group and from then on refuses to start
// another.
package procgroup

import (
	"errors"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// ErrStopped is what Start returns once StopAll has run: Arbor is quitting.
var ErrStopped = errors.New("Arbor is quitting")

const stopWait = 3 * time.Second

var live = struct {
	mu      sync.Mutex
	stopped bool
	cmds    map[*exec.Cmd]chan struct{}
}{cmds: map[*exec.Cmd]chan struct{}{}}

// Own makes the program lead a process group of its own.
func Own(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// Kill ends every process in the program's group. A group with no member left
// is not signalled, because its id could by then belong to another group.
func Kill(cmd *exec.Cmd) {
	signal(cmd, syscall.SIGKILL)
}

func signal(cmd *exec.Cmd, sig syscall.Signal) {
	if cmd.Process == nil {
		return
	}
	pgid := cmd.Process.Pid
	if syscall.Kill(-pgid, 0) != nil {
		return
	}
	_ = syscall.Kill(-pgid, sig)
}

func Stop(cmd *exec.Cmd, exited <-chan struct{}, grace time.Duration) {
	signal(cmd, syscall.SIGINT)
	select {
	case <-exited:
	case <-time.After(grace):
	}
	Kill(cmd)
}

// Start starts the program and records it, in one step under the registry's
// lock, so StopAll either sees it or ran before it started (and then Start
// refuses). The returned function ends whatever is left in the program's
// group and forgets the program; call it once the program has been waited for.
func Start(cmd *exec.Cmd) (func(), error) {
	live.mu.Lock()
	defer live.mu.Unlock()
	if live.stopped {
		return nil, ErrStopped
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	live.cmds[cmd] = done
	return func() {
		Kill(cmd)
		live.mu.Lock()
		delete(live.cmds, cmd)
		live.mu.Unlock()
		close(done)
	}, nil
}

// StopAll ends the group of every recorded program, waits a little for them
// to be reaped, and makes every later Start fail with ErrStopped. Arbor calls
// it when it quits.
func StopAll() {
	live.mu.Lock()
	live.stopped = true
	var waits []chan struct{}
	for cmd, done := range live.cmds {
		Kill(cmd)
		waits = append(waits, done)
	}
	live.mu.Unlock()
	deadline := time.After(stopWait)
	for _, done := range waits {
		select {
		case <-done:
		case <-deadline:
			return
		}
	}
}

// ReopenForTest lets Start work again after StopAll. Only tests that quit a model
// and then run another program call it; Arbor itself never does.
func ReopenForTest() {
	live.mu.Lock()
	live.stopped = false
	live.mu.Unlock()
}
