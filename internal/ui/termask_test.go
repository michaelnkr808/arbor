//go:build darwin || linux

package ui

import (
	"os"
	"syscall"
	"testing"
	"time"
)

// A signal that would end Arbor during the wait puts the terminal's mode
// back first, then has its usual effect (here a stand-in for raising it).
func TestRestoreOnSignalPutsTheModeBackFirst(t *testing.T) {
	order := make(chan string, 2)
	raised := make(chan os.Signal, 1)
	stop := restoreOnSignal(func() { order <- "restore" }, func(s os.Signal) { order <- "raise"; raised <- s })
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-raised:
		if s != syscall.SIGHUP {
			t.Errorf("raised %v, want SIGHUP", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the signal was not handled")
	}
	stop()
	if a, b := <-order, <-order; a != "restore" || b != "raise" {
		t.Errorf("order %s, %s; want restore, raise", a, b)
	}
	// No signal: stopping does neither.
	stop = restoreOnSignal(func() { t.Error("restored without a signal") }, func(os.Signal) { t.Error("raised without a signal") })
	stop()
}
