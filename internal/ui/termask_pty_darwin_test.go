package ui

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// openPty opens a pseudo-terminal: master is the terminal's side (what a
// terminal emulator holds), slave is what a program in it sees.
func openPty(t *testing.T) (master, slave *os.File) {
	t.Helper()
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skip("no pseudo-terminals here:", err)
	}
	fd := m.Fd()
	for _, req := range []uintptr{unix.TIOCPTYGRANT, unix.TIOCPTYUNLK} {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, 0); e != 0 {
			t.Fatal(e)
		}
	}
	buf := make([]byte, 128)
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&buf[0]))); e != 0 {
		t.Fatal(e)
	}
	s, err := os.OpenFile(string(buf[:bytes.IndexByte(buf, 0)]), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(); m.Close() })
	return m, s
}

// terminal plays the terminal on master: it records everything written to
// it and, once the question has come, writes reply.
type terminal struct {
	mu   sync.Mutex
	seen []byte
}

func (tm *terminal) play(master *os.File, reply string) {
	buf := make([]byte, 1024)
	answered := false
	for {
		n, err := master.Read(buf)
		if err != nil {
			return
		}
		tm.mu.Lock()
		tm.seen = append(tm.seen, buf[:n]...)
		ask := !answered && bytes.Contains(tm.seen, []byte("\x1b[c"))
		tm.mu.Unlock()
		if ask && reply != "" {
			answered = true
			master.Write([]byte(reply))
		}
	}
}

func (tm *terminal) got() string {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return string(tm.seen)
}

// AskTerminal on a real (pseudo-)terminal: the question is written, the
// answers and a key typed meanwhile are read, nothing is echoed back onto the
// screen, and the terminal's mode afterwards is exactly what it was before.
func TestAskTerminalOnAPseudoTerminal(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		finished    bool
	}{
		{"answers", "j\x1b]10;rgb:dddd/cccc/bbbb\x1b\\\x1b]11;rgb:2020/1c1c/1818\x1b\\" + da1, true},
		{"no answer", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			master, slave := openPty(t)
			before, err := unix.IoctlGetTermios(int(slave.Fd()), ioctlGetTermios)
			if err != nil {
				t.Fatal(err)
			}
			tm := &terminal{}
			go tm.play(master, tc.reply)
			a := AskTerminal(slave, slave, "xterm-256color", 200*time.Millisecond)
			after, err := unix.IoctlGetTermios(int(slave.Fd()), ioctlGetTermios)
			if err != nil {
				t.Fatal(err)
			}
			if *after != *before {
				t.Errorf("the terminal's mode was not put back:\nbefore %+v\nafter  %+v", *before, *after)
			}
			if !a.Asked || a.Finished != tc.finished {
				t.Errorf("answer = %+v", a)
			}
			if tc.finished && (a.Colours != TermColours{FG: "#ddccbb", BG: "#201c18"} || string(a.Typed) != "j") {
				t.Errorf("colours %+v typed %q", a.Colours, a.Typed)
			}
			time.Sleep(50 * time.Millisecond)
			if got := tm.got(); got != string(termQuery()) {
				t.Errorf("the terminal got %q, want only the question (nothing echoed)", got)
			}
			if strings.Contains(tm.got(), "rgb:") {
				t.Error("an answer was echoed")
			}
		})
	}
}
