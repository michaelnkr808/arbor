package openfiles

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestALookThatHangsIsWaitedForOnceNotForEachAgent(t *testing.T) {
	var asked atomic.Int32
	stop := make(chan struct{})
	defer close(stop)
	p := &prober{timeout: 50 * time.Millisecond, run: func(context.Context, string) ([]byte, error) {
		asked.Add(1)
		<-stop
		return nil, nil
	}}
	start := time.Now()
	for range 40 {
		if _, err := p.read(context.Background(), "codex"); !errors.Is(err, errHung) {
			t.Fatalf("%v", err)
		}
	}
	if took := time.Since(start); asked.Load() != 1 || took > time.Second {
		t.Errorf("asked %d times in %s", asked.Load(), took)
	}
	p.hungAt = time.Now().Add(-hungFor)
	p.run = func(context.Context, string) ([]byte, error) { return []byte("p1"), nil }
	if out, err := p.read(context.Background(), "codex"); err != nil || string(out) != "p1" {
		t.Errorf("later: %q %v", out, err)
	}
}

func TestACancelledLookIsNotRememberedAsHung(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := &prober{timeout: time.Minute, run: func(ctx context.Context, _ string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	if _, err := p.read(ctx, "codex"); !errors.Is(err, context.Canceled) || !p.hungAt.IsZero() {
		t.Errorf("%v, hung at %v", err, p.hungAt)
	}
}
