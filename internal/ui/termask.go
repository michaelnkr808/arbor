//go:build darwin || linux

package ui

import (
	"errors"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Asking the terminal (task "look"). The question goes out once, before
// bubbletea takes the keyboard, with the keyboard in raw mode so the answers
// are never echoed onto the screen. Reading stops at the DA1 answer (which
// comes last) or after the timeout, whichever is first. Any key typed
// meanwhile is handed back in TermAnswer.Typed (StartModel gives it to Arbor
// first); nothing is lost.
//
// The terminal's own mode is put back on every way out: each return, and
// SIGINT, SIGTERM, SIGHUP or SIGQUIT arriving during the wait (the mode is put
// back, then the signal is raised again so it does what it would have done).
//
// One gap is left on purpose: between putting the mode back here and
// bubbletea switching to raw mode a moment later, an answer arriving after
// the deadline is echoed by the terminal onto the normal screen. Keeping raw
// mode on through that gap is not safe: bubbletea writes down the mode it finds
// as the one to give back, and gives it back not only when Arbor quits but
// also around every program it runs in the foreground (the editor, an
// attached agent), which would then get a raw, echo-less terminal. The gap is
// the time NewProgram and the start of Run take, and it only matters when the
// terminal did not answer within the timeout.

// AskTerminal asks the terminal on in/out for its colours. It asks only when
// both are terminals and TERM is a terminal that understands the question
// (not empty, "dumb" or the Linux console, which would print it); otherwise it
// writes nothing and Asked is false.
func AskTerminal(in, out *os.File, term string, timeout time.Duration) TermAnswer {
	if in == nil || out == nil || !askableTerm(term) {
		return TermAnswer{}
	}
	inFd, outFd := int(in.Fd()), int(out.Fd())
	old, err := unix.IoctlGetTermios(inFd, ioctlGetTermios)
	if err != nil {
		return TermAnswer{}
	}
	if _, err := unix.IoctlGetTermios(outFd, ioctlGetTermios); err != nil {
		return TermAnswer{}
	}
	var once sync.Once
	restore := func() { once.Do(func() { _ = unix.IoctlSetTermios(inFd, ioctlSetTermios, old) }) }
	stop := restoreOnSignal(restore, reraise)
	defer stop()
	defer restore()
	if err := unix.IoctlSetTermios(inFd, ioctlSetTermios, rawTermios(*old)); err != nil {
		return TermAnswer{}
	}
	return askOver(out, func(wait time.Duration) ([]byte, error) { return readWithin(inFd, wait) }, timeout)
}

// rawTermios is t in raw mode, as bubbletea sets it: no echo, no line
// editing, no signals from keys (Ctrl-C arrives as a key and is handed on).
func rawTermios(t unix.Termios) *unix.Termios {
	t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	t.Oflag &^= unix.OPOST
	t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	t.Cflag &^= unix.CSIZE | unix.PARENB
	t.Cflag |= unix.CS8
	t.Cc[unix.VMIN] = 1
	t.Cc[unix.VTIME] = 0
	return &t
}

// stopSignals are the signals that would end Arbor during the wait.
var stopSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT}

// restoreOnSignal catches stopSignals until the returned stop is called; one
// arriving runs restore, then again (raise) so it has its usual effect.
func restoreOnSignal(restore func(), raise func(os.Signal)) (stop func()) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, stopSignals...)
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		select {
		case s := <-sigs:
			restore()
			signal.Stop(sigs)
			raise(s)
		case <-done:
		}
	}()
	return func() {
		signal.Stop(sigs)
		close(done)
		<-finished
	}
}

// reraise gives s its default effect: the handler is reset and s is sent to
// this process again.
func reraise(s os.Signal) {
	signal.Reset(s)
	if sig, ok := s.(syscall.Signal); ok {
		_ = syscall.Kill(syscall.Getpid(), sig)
	}
}

// askableTerm is false for the terminals that would print the question.
func askableTerm(term string) bool {
	return term != "" && term != "dumb" && term != "linux"
}

// readWithin reads what fd has within wait: nil when nothing came.
func readWithin(fd int, wait time.Duration) ([]byte, error) {
	deadline := time.Now().Add(wait)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return nil, nil
		}
		var set unix.FdSet
		set.Zero()
		set.Set(fd)
		tv := unix.NsecToTimeval(left.Nanoseconds())
		n, err := unix.Select(fd+1, &set, nil, nil, &tv)
		if errors.Is(err, unix.EINTR) {
			continue // the Go runtime's own signals interrupt select
		}
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, nil
		}
		buf := make([]byte, 1024)
		m, err := unix.Read(fd, buf)
		if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if m == 0 {
			return nil, io.EOF
		}
		return buf[:m], nil
	}
}
