package main

import (
	"context"
	"os"
	"sync/atomic"
	"testing"

	"github.com/michaelnkr808/arbor/internal/setupscan"
)

type scanWatch struct {
	ints  chan os.Signal
	ended atomic.Int32
	exits chan int
	undo  func()
}

func newScanWatch() *scanWatch {
	w := &scanWatch{ints: make(chan os.Signal, 1), exits: make(chan int, 4)}
	w.undo = watchScanInterrupt(w.ints, func() {}, func() { w.ended.Add(1) }, func(code int) { w.exits <- code })
	return w
}

func TestInterruptDuringTheQuickScanQuits(t *testing.T) {
	w := newScanWatch()
	w.ints <- os.Interrupt
	if code := <-w.exits; code != 130 {
		t.Errorf("exit status %d, want 130", code)
	}
	if w.ended.Load() != 1 {
		t.Errorf("ended %d times, want once", w.ended.Load())
	}
	w.undo()
}

func TestInterruptAsTheQuickScanEndsIsNotSwallowed(t *testing.T) {
	for i := 0; i < 200; i++ {
		w := newScanWatch()
		w.ints <- os.Interrupt
		w.undo()
		select {
		case code := <-w.exits:
			if code != 130 {
				t.Fatalf("exit status %d, want 130", code)
			}
		default:
			t.Fatalf("round %d: the interrupt was dropped and the offer would carry on", i)
		}
		if w.ended.Load() != 1 {
			t.Fatalf("ended %d times, want once", w.ended.Load())
		}
	}
}

func TestNoInterruptLeavesTheQuickScanAlone(t *testing.T) {
	w := newScanWatch()
	w.undo()
	w.undo()
	if w.ended.Load() != 0 || len(w.exits) != 0 {
		t.Errorf("ended %d, exits %d, want none", w.ended.Load(), len(w.exits))
	}
}

func TestOfferQuitsOnAnInterruptDuringItsScan(t *testing.T) {
	w := newOfferWorld(t)
	watch := newScanWatch()
	o := w.offer("n\n", somethingToBring(), nil, 0)
	o.scan = func(context.Context) (setupscan.Report, error) {
		watch.ints <- os.Interrupt
		return somethingToBring(), nil
	}
	o.scanning = func() func() { return watch.undo }
	o.run()
	select {
	case code := <-watch.exits:
		if code != 130 {
			t.Errorf("exit status %d, want 130", code)
		}
	default:
		t.Fatal("an interrupt during the scan did not quit")
	}
}
