package codexp

import (
	"bufio"
	"bytes"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// startInOwnGroup makes the child lead a new process group. Signals sent to
// the group reach the child and everything it started (helper programs and shell commands),
// so cancelling leaves no orphans. A negative pid in syscall.Kill means "the
// whole group with this id".
func startInOwnGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// signalGroup sends sig to every process in the child's group. Errors (such
// as "no such process" after everything already exited) are ignored.
//
// Signal 0 sends nothing; it only checks that the group still has a member.
// If nobody is left we skip the real signal, because a group id can in
// principle be handed to a new, unrelated group after the old one is gone.
// A tiny window remains between the check and the kill; it is accepted
// because it needs a full group to vanish and be recreated within microseconds.
func signalGroup(cmd *exec.Cmd, sig syscall.Signal) {
	if cmd.Process == nil {
		return
	}
	pgid := cmd.Process.Pid
	if syscall.Kill(-pgid, 0) != nil {
		return
	}
	_ = syscall.Kill(-pgid, sig)
}

// stopGroup asks the group to stop politely with SIGINT (what Ctrl-C sends),
// waits up to grace for the child to exit, then sends SIGKILL to the whole
// group no matter what, so stragglers cannot survive. exited is closed by
// whoever calls cmd.Wait.
func stopGroup(cmd *exec.Cmd, exited <-chan struct{}, grace time.Duration) {
	signalGroup(cmd, syscall.SIGINT)
	select {
	case <-exited:
	case <-time.After(grace):
	}
	signalGroup(cmd, sigKill)
}

// readLine reads one line (without its newline) from r. A line longer than
// max bytes is read and thrown away, and tooLong is true, so one huge line
// can neither break the reader nor use up memory. n is how many bytes the
// line took on the wire, for the total output cap.
//
// bufio.Reader.ReadSlice returns pieces of at most the buffer size and the
// error ErrBufferFull when the line is longer; we keep reading pieces until
// the newline arrives.
func readLine(r *bufio.Reader, max int) (line []byte, tooLong bool, n int, err error) {
	for {
		var piece []byte
		piece, err = r.ReadSlice('\n')
		n += len(piece)
		if !tooLong {
			if len(line)+len(piece) > max {
				tooLong = true
				line = nil
			} else {
				line = append(line, piece...)
			}
		}
		if err == bufio.ErrBufferFull {
			continue // the line goes on; read the next piece
		}
		if err == io.EOF && n > 0 {
			err = nil // a last line without a newline; EOF comes next call
		}
		return bytes.TrimRight(line, "\r\n"), tooLong, n, err
	}
}

// tailBuffer is a Writer that keeps only the last max bytes written to it,
// so a chatty stderr cannot use up memory. A mutex guards it because the
// copying goroutine writes while we may read.
type tailBuffer struct {
	mu   sync.Mutex
	data []byte
	max  int
}

// Write appends p and drops the oldest bytes if the buffer is over its limit.
func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if len(b.data) > b.max {
		b.data = b.data[len(b.data)-b.max:]
	}
	return len(p), nil // always report everything as written
}

// lastLines returns the last n non-empty lines, cleaned of terminal escape
// codes, joined with " / " so they fit in one error message.
func (b *tailBuffer) lastLines(n int) string {
	b.mu.Lock()
	text := string(b.data)
	b.mu.Unlock()
	var lines []string
	for _, l := range strings.Split(escapeCodes.ReplaceAllString(text, ""), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " / ")
}

// escapeCodes matches terminal control sequences (colours, cursor moves).
var escapeCodes = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07`)

// sigKill is the signal that cannot be ignored.
const sigKill = syscall.SIGKILL
