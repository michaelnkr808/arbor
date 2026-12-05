package testkit

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/michaelnkr808/arbor/internal/llm"
)

// FakeProvider is a stand-in llm.Provider used only to test the app's own
// logic (streaming into nodes, cancelling, folding). It is never part of the
// real binary and proves nothing about the real API.
type FakeProvider struct {
	Chunks []string // text sent as separate EventText events
	Err    error    // if set, sent as an EventError after the chunks
	Usage  llm.Usage
	// Stop is the neutral Stop reason on Done; empty means StopFinished.
	Stop llm.StopReason
	// Gate, if non-nil, makes the stream wait for a value after the first
	// chunk. Tests use it to pause mid-stream.
	Gate chan struct{}
	// Script, if set, picks the chunks for a request (lets two nodes get
	// different replies from the same fake).
	Script func(req llm.Request) []string
	// Pre are events (usage, thinking) sent before the first chunk.
	Pre []llm.Event
	// Session, if set, picks the Session id the Done event carries. Like the
	// real claudecode provider, a OneShot request gets none.
	Session func(req llm.Request) string

	// Live counts stream goroutines that have not exited yet.
	Live atomic.Int32

	mu       sync.Mutex
	Requests []llm.Request // every request received
}

func (f *FakeProvider) Name() string  { return "anthropic" }
func (f *FakeProvider) Model() string { return "fake-model" }

func (f *FakeProvider) LastRequest() llm.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Requests[len(f.Requests)-1]
}

// RequestCount is how many requests have been received so far. Use it (and
// AllRequests) rather than reading Requests while a stream may still be running.
func (f *FakeProvider) RequestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.Requests)
}

// AllRequests is a copy of every request received so far.
func (f *FakeProvider) AllRequests() []llm.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]llm.Request(nil), f.Requests...)
}

// Stream sends the scripted chunks from a goroutine and honors cancellation
// the same way a real provider does: it stops and closes the channel.
func (f *FakeProvider) Stream(ctx context.Context, req llm.Request) <-chan llm.Event {
	f.mu.Lock()
	f.Requests = append(f.Requests, req)
	f.mu.Unlock()
	chunks := f.Chunks
	if f.Script != nil {
		chunks = f.Script(req)
	}
	out := make(chan llm.Event)
	f.Live.Add(1)
	go func() {
		defer f.Live.Add(-1)
		defer close(out)
		for _, ev := range f.Pre {
			if !llm.Emit(ctx, out, ev) {
				return
			}
		}
		for i, c := range chunks {
			if !llm.Emit(ctx, out, llm.Event{Kind: llm.EventText, Text: c}) {
				return
			}
			if i == 0 && f.Gate != nil {
				select {
				case <-f.Gate:
				case <-ctx.Done():
					return
				case <-time.After(5 * time.Second):
					return
				}
			}
		}
		if f.Err != nil {
			llm.Emit(ctx, out, llm.Event{Kind: llm.EventError, Err: f.Err})
			return
		}
		// Like a real provider, the final message carries a reasoning block.
		// The app must never save it.
		reasoning := llm.Block{Kind: llm.BlockReasoning, Reasoning: &llm.Reasoning{
			Provider: "anthropic", Data: json.RawMessage(`"` + TestReasoning + `"`)}}
		stop := f.Stop
		if stop == "" {
			stop = llm.StopFinished
		}
		done := llm.Event{Kind: llm.EventDone, Usage: f.Usage, StopReason: stop, RawStopReason: "end_turn",
			Message: llm.Message{Role: llm.RoleAssistant, Blocks: []llm.Block{reasoning}}}
		if f.Session != nil && !req.OneShot {
			done.Session = f.Session(req)
		}
		llm.Emit(ctx, out, done)
	}()
	return out
}

// TestReasoning is a distinctive string that must never reach session.json.
const TestReasoning = "REASONING-PAYLOAD-d41d8cd9"

// WaitIdle waits until every stream goroutine has exited, failing the test if
// one is still running after a few seconds.
func (f *FakeProvider) WaitIdle() bool {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if f.Live.Load() == 0 {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}
