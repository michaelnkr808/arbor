package llm

import "context"

// Provider is what Arbor needs from a program that runs a model turn. It is a
// Go interface: any type with these three methods counts as a Provider, with
// no "implements" declaration needed. That lets the app work with Claude Code
// and Codex (and tests with a fake) through the same variable.
type Provider interface {
	// Name is the short provider ID: "claudecode" or "codex". It is also the
	// Provider value stamped on Reasoning blocks.
	Name() string
	// Model is the model name this provider sends requests to.
	Model() string
	// Stream starts a streamed model call and returns a channel of events.
	//
	// The work happens in a separate goroutine, which sends events on the
	// channel and closes it when finished, so a caller can simply write
	// "for ev := range ch". The last event before the close is EventDone or
	// EventError. Cancelling ctx stops the call; the channel is then
	// closed promptly. After a cancel the channel may simply close, with no
	// EventDone or EventError at all; an EventError may be delivered first if
	// the caller is still listening.
	//
	// Tool-call contract: callers run tool calls only from Done.Message, and
	// only when Done.StopReason == StopToolUse. EventToolUse is informational
	// (for showing progress) and may be missing, for example if the caller
	// cancels late. For a provider that runs tools itself (claudecode),
	// EventToolUse is always informational: those calls are already done, and
	// the reply never ends with StopToolUse. A translator holds tool calls back until the provider
	// reports the stop reason, emits EventToolUse only for StopToolUse, builds
	// Done.Message before emitting anything, and leaves tool-use blocks out of
	// Done.Message for any other stop reason (so a reply cut off by max tokens
	// never yields a half-built call). A stream that ends without the
	// provider's end marker is an EventError, never EventDone.
	Stream(ctx context.Context, req Request) <-chan Event
}

// Emit sends ev on out, giving up if ctx is cancelled first. It reports
// whether the event was delivered; a translator's goroutine should return when
// it gets false.
//
// Why not just "out <- ev"? If the receiver stops reading (say the user hit
// the kill key), a plain send would block forever and leak the goroutine. The
// select waits for either the send or the cancellation, whichever comes first.
// After cancellation an error event is still offered without blocking, so a
// receiver that is still listening learns why the stream ended.
func Emit(ctx context.Context, out chan<- Event, ev Event) bool {
	select {
	case out <- ev:
		return true
	case <-ctx.Done():
		if ev.Kind == EventError {
			select {
			case out <- ev:
			default:
			}
		}
		return false
	}
}
