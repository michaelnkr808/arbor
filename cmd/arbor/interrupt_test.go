package main

import (
	"bytes"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

type gateLock struct{ reached, release chan struct{} }

func (g gateLock) Lock() {
	close(g.reached)
	<-g.release
}

func (g gateLock) Unlock() {}

func TestInterruptEndsStartsOnlyAfterTheWriteLock(t *testing.T) {
	ints := make(chan os.Signal, 1)
	ints <- os.Interrupt
	gate := gateLock{reached: make(chan struct{}), release: make(chan struct{})}
	var ended atomic.Bool
	exits := make(chan int, 1)
	var out bytes.Buffer
	go stopOnInterrupt(ints, gate, func() { ended.Store(true) }, &out, func() string { return "Stopped. Added x." }, func(code int) { exits <- code })
	<-gate.reached
	if ended.Load() {
		t.Fatal("the programs a write starts were ended before the write lock was taken")
	}
	close(gate.release)
	if code := <-exits; code != 130 {
		t.Errorf("exit status %d, want 130", code)
	}
	if !ended.Load() {
		t.Error("what the scan started was not ended")
	}
	if !strings.Contains(out.String(), "Stopped. Added x.") {
		t.Errorf("stop line missing: %q", out.String())
	}
}
