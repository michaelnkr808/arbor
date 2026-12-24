package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

type loginShellSet struct {
	mu    sync.Mutex
	ended bool
	stops map[int]context.CancelFunc
	next  int
	wg    sync.WaitGroup
}

var loginShells loginShellSet

func (s *loginShellSet) enter(ctx context.Context) (context.Context, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return nil, nil, errors.New("Arbor is ending")
	}
	ctx, cancel := context.WithCancel(ctx)
	id := s.next
	s.next++
	if s.stops == nil {
		s.stops = map[int]context.CancelFunc{}
	}
	s.stops[id] = cancel
	s.wg.Add(1)
	return ctx, func() {
		cancel()
		s.mu.Lock()
		delete(s.stops, id)
		s.mu.Unlock()
		s.wg.Done()
	}, nil
}

func (s *loginShellSet) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
	for _, cancel := range s.stops {
		cancel()
	}
}

func (s *loginShellSet) over() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended
}

func (s *loginShellSet) end() {
	s.stop()
	s.wg.Wait()
}

func (s *loginShellSet) endOnSignal() func(kill func()) {
	signals := make(chan os.Signal, 1)
	for _, sig := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(sig) {
			signal.Notify(signals, sig)
		}
	}
	finished, watched := make(chan struct{}), make(chan struct{})
	var got os.Signal
	go func() {
		defer close(watched)
		select {
		case got = <-signals:
			s.stop()
		case <-finished:
		}
	}()
	return func(kill func()) {
		signal.Stop(signals)
		close(finished)
		<-watched
		if got == nil {
			select {
			case got = <-signals:
				s.stop()
			default:
				return
			}
		}
		kill()
		signalSelf(got.(syscall.Signal), signalLanding)
	}
}

const signalLanding = 300 * time.Millisecond

var killSelf = func(sig syscall.Signal) { _ = syscall.Kill(os.Getpid(), sig) }

func signalSelf(sig syscall.Signal, wait time.Duration) {
	killSelf(sig)
	time.Sleep(wait)
}
