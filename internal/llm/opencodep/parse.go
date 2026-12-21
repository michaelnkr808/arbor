package opencodep

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/michaelnkr808/arbor/internal/llm"
)

var errReaderGone = errors.New("the reader stopped listening")

var errNoUserMessage = errors.New("opencode: the conversation has no new user message to send")

type event struct {
	Type      string          `json:"type"`
	SessionID string          `json:"sessionID"`
	Attempt   json.RawMessage `json:"attempt"`
	Part      json.RawMessage `json:"part"`
	Error     json.RawMessage `json:"error"`
}

type part struct {
	Type   string `json:"type"`
	Text   string `json:"text"`
	Reason string `json:"reason"`
	Tokens struct {
		Input     int64 `json:"input"`
		Output    int64 `json:"output"`
		Reasoning int64 `json:"reasoning"`
		Cache     struct {
			Read  int64 `json:"read"`
			Write int64 `json:"write"`
		} `json:"cache"`
	} `json:"tokens"`
}

const keepLines = 5

type turn struct {
	ctx       context.Context
	out       chan<- llm.Event
	progress  func(string)
	onSession func(string)
	session   string
	text      strings.Builder
	steps     int
	reason    string
	usage     llm.Usage
	junk      []string
	retry     string
}

func (t *turn) keep(line []byte) {
	l := clip(string(line), 300)
	if l == "" {
		return
	}
	t.junk = append(t.junk, l)
	if len(t.junk) > keepLines {
		t.junk = t.junk[len(t.junk)-keepLines:]
	}
}

func (t *turn) detail(stderr *tailBuffer) string {
	if tail := stderr.lastLines(keepLines); tail != "" {
		return tail
	}
	if len(t.junk) > 0 {
		return strings.Join(t.junk, " / ")
	}
	if t.retry != "" {
		return "the last thing it said was that it " + t.retry
	}
	return ""
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(escapeCodes.ReplaceAllString(s, "")), " ")
	if len(s) > n {
		s = s[:n] + "..."
	}
	return s
}

func (t *turn) handle(line []byte) error {
	var ev event
	if json.Unmarshal(line, &ev) != nil {
		t.keep(line)
		return nil
	}
	if t.session == "" && sessionForm.MatchString(ev.SessionID) {
		t.session = ev.SessionID
		if t.onSession != nil {
			t.onSession(ev.SessionID)
		}
	}
	var pt part
	switch ev.Type {
	case "text", "reasoning", "step_finish":
		if len(ev.Part) > 0 && json.Unmarshal(ev.Part, &pt) != nil {
			t.keep(line)
			return nil
		}
	}
	switch ev.Type {
	case "text":
		if pt.Text == "" {
			return nil
		}
		text := pt.Text
		if t.text.Len() > 0 {
			text = "\n" + text
		}
		t.text.WriteString(text)
		if !llm.Emit(t.ctx, t.out, llm.Event{Kind: llm.EventText, Text: text}) {
			return errReaderGone
		}
	case "reasoning":
		if !llm.Emit(t.ctx, t.out, llm.Event{Kind: llm.EventThinking}) {
			return errReaderGone
		}
	case "step_finish":
		t.steps++
		t.reason = pt.Reason
		tk := pt.Tokens
		t.usage.InputTokens += tk.Input + tk.Cache.Read + tk.Cache.Write
		t.usage.OutputTokens += tk.Output + tk.Reasoning
	case "retry":
		e := readError(ev.Error)
		what := ""
		if n := strings.Trim(string(ev.Attempt), "\" "); n != "" && n != "null" {
			what += " (attempt " + clip(n, 10) + ")"
		}
		if why := e.plain(); why != "" {
			what += ": " + why
		}
		t.retry = "was retrying" + what
		if t.progress != nil {
			t.progress("OpenCode is retrying" + what)
		}
	case "error":
		e := readError(ev.Error)
		if e.empty() {
			e.raw = clip(string(line), 300)
		}
		return e
	default:
		if ev.Type == "" {
			t.keep(line)
		}
	}
	return nil
}

type jobError struct {
	kind    string
	message string
	raw     string
}

func (e *jobError) Error() string { return e.explain("").Error() }

func (e *jobError) empty() bool { return e.kind == "" && e.message == "" && e.raw == "" }

func readError(raw json.RawMessage) *jobError {
	e := &jobError{}
	if len(raw) == 0 || string(raw) == "null" {
		return e
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		e.message = clip(text, 500)
		return e
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		e.raw = clip(string(raw), 300)
		return e
	}
	e.kind = clip(stringField(fields, "type", "name"), 80)
	e.message = clip(stringField(fields, "message"), 500)
	if e.message == "" {
		var data map[string]json.RawMessage
		if json.Unmarshal(fields["data"], &data) == nil {
			e.message = clip(stringField(data, "message"), 500)
		}
	}
	if e.message == "" {
		e.raw = clip(string(raw), 300)
	}
	return e
}

func stringField(fields map[string]json.RawMessage, names ...string) string {
	for _, name := range names {
		var s string
		if json.Unmarshal(fields[name], &s) == nil && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func (e *jobError) plain() string {
	if e.message != "" {
		return e.message
	}
	if e.kind != "" {
		return e.kind
	}
	return e.raw
}

var creditKinds = []string{"provider.go-limit", "provider.budget-limit", "provider.model-budget-limit", "provider.quota"}

var creditWords = []string{"out of credit", "insufficient_quota", "insufficient credit", "insufficient balance", "credit balance", "spend limit", "billing", "quota exceeded", "usage limit reached"}

func (e *jobError) freeLimit() bool {
	m := strings.ToLower(e.message + " " + e.raw)
	return e.kind == "provider.free-limit" || strings.Contains(m, "free messages") || strings.Contains(m, "free usage limit") || strings.Contains(m, "freeusagelimiterror")
}

func (e *jobError) outOfCredit() bool {
	if slices.Contains(creditKinds, e.kind) {
		return true
	}
	m := strings.ToLower(e.message + " " + e.raw)
	for _, w := range creditWords {
		if strings.Contains(m, w) {
			return true
		}
	}
	return false
}

type ReportedError struct{ Text string }

func (e *ReportedError) Error() string { return e.Text }

func (e *jobError) explain(detail string) error {
	return &ReportedError{Text: e.words(detail)}
}

func (e *jobError) words(detail string) string {
	said := ""
	if e.message != "" {
		said = " OpenCode said: " + e.message
	}
	switch {
	case e.freeLimit():
		return "OpenCode's free messages for today are used up, so this job can't run on its free model until they reset. Choose another model, or connect a provider in OpenCode." + said
	case e.outOfCredit():
		return "OpenCode's account has no credit or usage left for this model, so this job can't run on it. Add credit or choose another model." + said
	case e.message != "":
		return "OpenCode: " + e.message
	}
	msg := "OpenCode reported an error"
	if e.kind != "" {
		msg += " (" + e.kind + ")"
	}
	if detail == "" {
		detail = e.raw
	}
	return withDetail(msg, detail).Error()
}

func (t *turn) finish() {
	stop := llm.StopOther
	switch t.reason {
	case "stop":
		stop = llm.StopFinished
	case "length":
		stop = llm.StopMaxTokens
	}
	text := t.text.String()
	msg := llm.Message{Role: llm.RoleAssistant}
	if text != "" {
		msg.Blocks = []llm.Block{{Kind: llm.BlockText, Text: text}}
	}
	llm.Emit(t.ctx, t.out, llm.Event{Kind: llm.EventDone, StopReason: stop, RawStopReason: t.reason, Usage: t.usage, Message: msg})
}

func buildPrompt(req llm.Request) (string, error) {
	conv := req.Conversation
	if len(conv) == 0 || conv[len(conv)-1].Role != llm.RoleUser {
		return "", errNoUserMessage
	}
	last := messageText(conv[len(conv)-1])
	if strings.TrimSpace(last) == "" {
		return "", errNoUserMessage
	}
	if len(conv) == 1 {
		return last, nil
	}
	var b strings.Builder
	b.WriteString("Earlier conversation:\n<earlier_conversation>\n")
	for _, m := range conv[:len(conv)-1] {
		label := "User"
		if m.Role == llm.RoleAssistant {
			label = "Assistant"
		}
		b.WriteString(label + ": " + messageText(m) + "\n\n")
	}
	b.WriteString("</earlier_conversation>\n\nNew message:\n" + last)
	return b.String(), nil
}

func messageText(m llm.Message) string {
	var parts []string
	for _, b := range m.Blocks {
		switch b.Kind {
		case llm.BlockText:
			parts = append(parts, b.Text)
		case llm.BlockToolUse:
			parts = append(parts, fmt.Sprintf("[called tool %s with %s]", b.ToolName, b.Input))
		case llm.BlockToolResult:
			parts = append(parts, fmt.Sprintf("[tool result: %s]", b.Text))
		case llm.BlockReasoning:
		}
	}
	return strings.Join(parts, "\n")
}

func readLine(r *bufio.Reader, max int) (line []byte, tooLong bool, n int, err error) {
	for {
		var piece []byte
		piece, err = r.ReadSlice('\n')
		n += len(piece)
		if !tooLong {
			if len(line)+len(piece) > max {
				tooLong = true
				line = nil
			} else {
				line = append(line, piece...)
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == io.EOF && n > 0 {
			err = nil
		}
		return bytes.TrimRight(line, "\r\n"), tooLong, n, err
	}
}

type tailBuffer struct {
	mu   sync.Mutex
	data []byte
	max  int
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if len(b.data) > b.max {
		b.data = b.data[len(b.data)-b.max:]
	}
	return len(p), nil
}

func (b *tailBuffer) lastLines(n int) string {
	b.mu.Lock()
	text := string(b.data)
	b.mu.Unlock()
	var lines []string
	for _, l := range strings.Split(escapeCodes.ReplaceAllString(text, ""), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " / ")
}

var escapeCodes = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07`)
