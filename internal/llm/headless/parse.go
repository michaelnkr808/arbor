package headless

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/michaelnkr808/arbor/internal/llm"
)

// wireLine is the part of one stream-json line that Arbor cares about. Every
// line is a JSON object with a "type"; the other fields depend on the type.
// Fields we do not list are ignored by encoding/json, which is also why
// unknown event types and new fields from future Claude Code versions are safe.
type wireLine struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`

	// system/init
	APIKeySource string `json:"apiKeySource"`

	// stream_event: a plain Anthropic streaming event.
	Event json.RawMessage `json:"event"`

	// user: the line that carries tool results back to the model.
	Message json.RawMessage `json:"message"`

	// rate_limit_event
	RateLimitInfo *wireRateLimit `json:"rate_limit_info"`

	// result
	SessionID  string            `json:"session_id"`
	IsError    bool              `json:"is_error"`
	Result     string            `json:"result"`
	Errors     []json.RawMessage `json:"errors"`
	StopReason string            `json:"stop_reason"`
	Usage      *wireUsage        `json:"usage"`
}

// wireUsage is the token count block of a result line.
type wireUsage struct {
	InputTokens         int64 `json:"input_tokens"`
	CacheCreationTokens int64 `json:"cache_creation_input_tokens"`
	CacheReadTokens     int64 `json:"cache_read_input_tokens"`
	OutputTokens        int64 `json:"output_tokens"`
}

// wireRateLimit is the payload of a rate_limit_event.
type wireRateLimit struct {
	RateLimitType string                `json:"rateLimitType"`
	ResetsAt      int64                 `json:"resetsAt"`
	Windows       map[string]wireWindow `json:"unifiedWindows"`
}

// wireWindow is one usage window. Utilization is a pointer so "missing" can be
// told apart from a real 0.
type wireWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    int64    `json:"resetsAt"`
}

// wireStream is an Anthropic streaming event (the inside of a stream_event).
type wireStream struct {
	Type         string `json:"type"`
	Index        int    `json:"index"`
	ContentBlock struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"content_block"`
	Delta struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		PartialJSON string `json:"partial_json"`
	} `json:"delta"`
}

// errReaderGone means the caller stopped listening (context cancelled); the
// translator should stop quietly.
var errReaderGone = errors.New("headless: reader went away")

// errBilling is the plain-words error for the billing guard.
var errBilling = errors.New("Claude Code is using an API key, not your subscription; Arbor refused to continue")

// errNoInit is reported when a model event arrives before the init event, so
// the billing guard could not run.
var errNoInit = errors.New("Claude Code did not report how it is signed in; Arbor refused to continue")

// pendingTool is a tool_use block still being streamed.
type pendingTool struct {
	id, name string
	input    strings.Builder
}

// turn holds everything learned while reading one reply.
type turn struct {
	ctx context.Context
	out chan<- llm.Event
	// oneShot is true when no session is kept, so Done.Session stays empty.
	oneShot bool

	// sawInit is atomic because the start-up timeout reads it from another
	// goroutine.
	sawInit atomic.Bool
	// text is all reply text so far, for Done.Message.
	text strings.Builder
	// tools are tool_use blocks being built, keyed by block index. The map is
	// reset at each message_start because indexes restart in every message.
	tools map[int]*pendingTool

	// result is set when the result line arrives.
	result *wireLine
}

// handle processes one line. A non-nil error is fatal: the caller sends it as
// an EventError (or just stops, for errReaderGone).
func (t *turn) handle(raw []byte) error {
	var l wireLine
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil // not JSON (stray output): skip it
	}
	if !t.sawInit.Load() && needsInit(l.Type) {
		return noInitError(l)
	}
	switch l.Type {
	case "system":
		return t.handleSystem(l)
	case "stream_event":
		return t.handleStream(l.Event)
	case "rate_limit_event":
		return t.handleRateLimit(l.RateLimitInfo)
	case "user":
		return t.handleUser(l.Message)
	case "result":
		t.result = &l
	}
	// "assistant" lines repeat what stream_event already told us, and any
	// other type is unknown: skipped.
	return nil
}

// noInitError is the error for a line that arrived before the init event. A
// failed result line there means Claude Code gave up before it started (for
// example, it refused to resume a session started in Code Mode), so its own
// words are the reason and they are passed on. Either way it stays an error:
// a run with no init is never treated as signed in, and a successful result
// before init is still refused by the billing guard.
func noInitError(l wireLine) error {
	if l.Type == "result" && (l.IsError || (l.Subtype != "" && l.Subtype != "success")) {
		return fmt.Errorf("Claude Code stopped before it started: %w", resultError(&l))
	}
	return errNoInit
}

// needsInit is true for line types that mean the model is already working, so
// the init event (and with it the billing check) must have come first.
func needsInit(typ string) bool {
	return typ == "stream_event" || typ == "assistant" || typ == "user" || typ == "result"
}

// handleSystem runs the billing guard on the init event. Other system events
// (hooks, status, thinking token counts) are skipped.
func (t *turn) handleSystem(l wireLine) error {
	if l.Subtype != "init" || t.sawInit.Load() {
		return nil
	}
	t.sawInit.Store(true)
	// "none" means no API key: Claude Code is on the subscription login.
	// Anything else (including a missing field) is refused.
	if l.APIKeySource != "none" {
		return errBilling
	}
	return nil
}

// handleStream maps one Anthropic streaming event to Arbor events.
func (t *turn) handleStream(raw json.RawMessage) error {
	var e wireStream
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil
	}
	switch e.Type {
	case "message_start":
		t.tools = map[int]*pendingTool{}
		// A turn can hold several assistant messages (text, a tool call,
		// more text). Keep a line break between them so words do not run
		// together; it is sent as text too, so the stream matches Done.
		if t.text.Len() > 0 {
			t.text.WriteString("\n")
			return t.emit(llm.Event{Kind: llm.EventText, Text: "\n"})
		}
	case "content_block_start":
		return t.blockStart(e)
	case "content_block_delta":
		return t.blockDelta(e)
	case "content_block_stop":
		return t.blockStop(e.Index)
	}
	return nil
}

// blockStart notes a tool_use block or shows the thinking indicator.
func (t *turn) blockStart(e wireStream) error {
	switch e.ContentBlock.Type {
	case "tool_use":
		if t.tools == nil {
			t.tools = map[int]*pendingTool{}
		}
		t.tools[e.Index] = &pendingTool{id: e.ContentBlock.ID, name: e.ContentBlock.Name}
	case "thinking", "redacted_thinking":
		return t.emit(llm.Event{Kind: llm.EventThinking})
	}
	return nil
}

// blockDelta forwards reply text and collects tool input pieces.
func (t *turn) blockDelta(e wireStream) error {
	switch e.Delta.Type {
	case "text_delta":
		if e.Delta.Text == "" {
			return nil
		}
		t.text.WriteString(e.Delta.Text)
		return t.emit(llm.Event{Kind: llm.EventText, Text: e.Delta.Text})
	case "input_json_delta":
		if p := t.tools[e.Index]; p != nil {
			p.input.WriteString(e.Delta.PartialJSON)
		}
	}
	return nil
}

// blockStop finishes a tool_use block: it is shown right away as progress and
// kept for finish.
func (t *turn) blockStop(index int) error {
	p := t.tools[index]
	if p == nil {
		return nil
	}
	delete(t.tools, index)
	input := p.input.String()
	if input == "" {
		input = "{}" // a tool with no arguments streams no input pieces
	}
	// The name is the tool's own ("read_file"): Claude Code's "mcp__arbor__"
	// prefix is removed so the app can tell Arbor's tools by their plain names.
	use := llm.ToolUse{ID: p.id, Name: strings.TrimPrefix(p.name, mcpPrefix), Input: json.RawMessage(input)}
	return t.emit(llm.Event{Kind: llm.EventToolUse, ToolUse: use})
}

// maxResultChars caps the result text carried by an EventToolResult. The app
// only shows that a tool ran, so the start of the text is plenty, and a file
// read can be a hundred thousand characters.
const maxResultChars = 2000

// wireUserMessage is the "message" of a user line: a list of content blocks.
type wireUserMessage struct {
	Content []struct {
		Type      string          `json:"type"`
		ToolUseID string          `json:"tool_use_id"`
		IsError   bool            `json:"is_error"`
		Content   json.RawMessage `json:"content"`
	} `json:"content"`
}

// handleUser turns each tool_result block of a user line into an
// EventToolResult. (Claude Code runs the tool and reports the result in the
// stream; the model has already seen it.) A user line whose content is plain
// text, or anything unexpected, is skipped.
func (t *turn) handleUser(raw json.RawMessage) error {
	var m wireUserMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil // content can be a plain string: not a tool result
	}
	for _, b := range m.Content {
		if b.Type != "tool_result" {
			continue
		}
		res := llm.ToolResult{ToolID: b.ToolUseID, Content: shortenRunes(resultText(b.Content), maxResultChars), IsError: b.IsError}
		if err := t.emit(llm.Event{Kind: llm.EventToolResult, ToolResult: res}); err != nil {
			return err
		}
	}
	return nil
}

// resultText reads a tool_result's content, which is either a plain string
// or a list of blocks of which the text ones are joined.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// shortenRunes cuts s to at most n characters (not bytes, so a multi-byte
// character is never split).
func shortenRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n])
}

// handleRateLimit turns the subscription window report into an EventUsage.
// One event can report both windows, so each one that has a figure gets its
// own EventUsage.
func (t *turn) handleRateLimit(info *wireRateLimit) error {
	for _, w := range windowsFrom(info) {
		if err := t.emit(llm.Event{Kind: llm.EventUsage, Window: w}); err != nil {
			return err
		}
	}
	return nil
}

// emit sends ev, or reports that the reader is gone.
func (t *turn) emit(ev llm.Event) error {
	if !llm.Emit(t.ctx, t.out, ev) {
		return errReaderGone
	}
	return nil
}

// windowsFrom converts every window in the event that has a figure: the one
// the event names (rateLimitType) and any other the event lists, such as both
// the 5-hour and the weekly one. Before, only the named window was read, so an
// event that named a window with no utilization gave no figure even when the
// other window had one. A window with no utilization is skipped on its own:
// the caller keeps its last good figure. The result is in a fixed order
// (5-hour, week, then any other by name).
func windowsFrom(info *wireRateLimit) []llm.UsageWindow {
	if info == nil {
		return nil
	}
	var keys []string
	for key := range info.Windows {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if ri, rj := windowRank(keys[i]), windowRank(keys[j]); ri != rj {
			return ri < rj
		}
		return keys[i] < keys[j]
	})
	var out []llm.UsageWindow
	for _, key := range keys {
		win := info.Windows[key]
		if win.Utilization == nil {
			continue
		}
		resets := win.ResetsAt
		if resets == 0 && key == info.RateLimitType {
			resets = info.ResetsAt
		}
		w := llm.UsageWindow{Key: key, Label: windowLabel(key), Used: *win.Utilization}
		if resets > 0 {
			w.ResetsAt = time.Unix(resets, 0)
		}
		out = append(out, w)
	}
	return out
}

// windowRank puts the 5-hour window before the weekly one.
func windowRank(key string) int {
	switch key {
	case "five_hour":
		return 0
	case "seven_day":
		return 1
	}
	return 2
}

// windowLabel turns Claude Code's window name into words for the header.
func windowLabel(kind string) string {
	switch kind {
	case "seven_day":
		return "week"
	case "five_hour":
		return "5 hours"
	}
	return strings.ReplaceAll(kind, "_", " ")
}

// finish sends the last event for the turn, from the result line. The caller
// has already checked that a result arrived.
func (t *turn) finish() {
	r := t.result
	if r.IsError || (r.Subtype != "" && r.Subtype != "success") {
		llm.Emit(t.ctx, t.out, llm.Event{Kind: llm.EventError, Err: resultError(r)})
		return
	}
	stop := mapStopReason(r.StopReason)
	msg := llm.Message{Role: llm.RoleAssistant}
	if t.text.Len() > 0 {
		msg.Blocks = append(msg.Blocks, llm.Block{Kind: llm.BlockText, Text: t.text.String()})
	}
	// Claude Code already ran every tool call itself, so there is never a
	// call left for the caller to run: tool blocks stay out of the message and
	// a raw "tool_use" stop reason counts as a normal finish (the raw value is
	// still kept in RawStopReason).
	if stop == llm.StopToolUse {
		stop = llm.StopFinished
	}
	llm.Emit(t.ctx, t.out, llm.Event{
		Kind:          llm.EventDone,
		StopReason:    stop,
		RawStopReason: r.StopReason,
		Usage:         usageOf(r.Usage),
		Message:       msg,
		Session:       t.sessionID(),
	})
}

// sessionID is the id to hand back for the next turn. A one-shot call keeps no
// session (Claude Code reports an id, but nothing was saved under it).
func (t *turn) sessionID() string {
	if t.oneShot {
		return ""
	}
	return t.result.SessionID
}

// usageOf converts the result's token counts. Input includes cached tokens,
// so the figure is the real prompt size.
func usageOf(u *wireUsage) llm.Usage {
	if u == nil {
		return llm.Usage{}
	}
	return llm.Usage{
		InputTokens:  u.InputTokens + u.CacheCreationTokens + u.CacheReadTokens,
		OutputTokens: u.OutputTokens,
	}
}

// mapStopReason converts the model's stop_reason into the neutral value. An
// empty one (not reported) counts as a normal finish.
func mapStopReason(raw string) llm.StopReason {
	switch raw {
	case "", "end_turn", "stop_sequence":
		return llm.StopFinished
	case "tool_use":
		return llm.StopToolUse
	case "max_tokens":
		return llm.StopMaxTokens
	}
	return llm.StopOther
}

// resultError builds an error from a failed result line, using Claude Code's
// own words when it gave any.
func resultError(r *wireLine) error {
	var parts []string
	if r.Result != "" {
		parts = append(parts, r.Result)
	}
	for _, e := range r.Errors {
		var s string
		if json.Unmarshal(e, &s) != nil {
			s = string(e) // not a plain string: show the raw JSON
		}
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return fmt.Errorf("Claude Code reported a failure (%s)", r.Subtype)
	}
	return errors.New(strings.Join(parts, "; "))
}
