package codexp

import (
	"encoding/json"

	"github.com/michaelnkr808/arbor/internal/llm"
)

// wireLine is the part of one `codex exec --json` line that Arbor cares about.
// Every line is a JSON object with a "type". Fields not listed here are
// ignored by encoding/json, which is also why unknown event types and new
// fields from future Codex versions are safe.
type wireLine struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"` // thread.started
	Message  string `json:"message"`   // error

	Item  *wireItem  `json:"item"`  // item.started, item.completed
	Usage *wireUsage `json:"usage"` // turn.completed
	Error *wireError `json:"error"` // turn.failed
}

// wireItem is one thing the model did: a message, a command, or a notice.
type wireItem struct {
	Type string `json:"type"` // "agent_message", "command_execution", "error", ...
	Text string `json:"text"` // agent_message
}

// wireUsage is the token count block of a turn.completed line.
type wireUsage struct {
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
}

// wireError is the payload of a turn.failed line.
type wireError struct {
	Message string `json:"message"`
}

// turn collects what one Codex call reports, line by line.
type turn struct {
	sawThread bool // a thread.started line arrived (the process started fine)
	thread    string
	text      string // the last agent_message seen: the final reply
	hasText   bool   // the last agent_message had text
	// skippedLong is true when a line over the length cap was thrown away
	// after the last agent_message. That line could have been the reply, so a
	// turn that ends this way is an error, not a short answer.
	skippedLong bool
	usage       llm.Usage
	completed   bool   // turn.completed arrived
	failure     string // message from turn.failed
	lastError   string // message from the last top-level error line
}

// handle reads one line. A line that is not JSON (a stray log line) is
// skipped; nothing in a line is trusted beyond the fields above.
func (t *turn) handle(line []byte) {
	var w wireLine
	if err := json.Unmarshal(line, &w); err != nil {
		return
	}
	switch w.Type {
	case "thread.started":
		t.sawThread = true
		t.thread = w.ThreadID
	case "item.completed":
		if w.Item != nil && w.Item.Type == "agent_message" {
			// The last message is the reply, even when it is empty.
			t.text, t.hasText = w.Item.Text, w.Item.Text != ""
			t.skippedLong = false
		}
	case "turn.completed":
		t.completed = true
		if w.Usage != nil {
			t.usage = llm.Usage{InputTokens: w.Usage.InputTokens, OutputTokens: w.Usage.OutputTokens}
		}
	case "turn.failed":
		t.failure = "Codex failed"
		if w.Error != nil && w.Error.Message != "" {
			t.failure = w.Error.Message
		}
	case "error":
		t.lastError = w.Message
	}
}

// doneEvent builds the EventDone for a completed turn. The Session is the
// thread id, except for a one-shot call, whose thread is ephemeral and cannot
// be resumed.
func (t *turn) doneEvent(oneShot bool) llm.Event {
	ev := llm.Event{
		Kind:          llm.EventDone,
		Usage:         t.usage,
		StopReason:    llm.StopFinished,
		RawStopReason: "completed",
		Message: llm.Message{
			Role:   llm.RoleAssistant,
			Blocks: []llm.Block{{Kind: llm.BlockText, Text: t.text}},
		},
	}
	if !oneShot {
		ev.Session = t.thread
	}
	return ev
}
