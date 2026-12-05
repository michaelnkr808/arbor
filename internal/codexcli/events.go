package codexcli

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Limits that keep a runaway Codex from using up memory.
const (
	// maxLine is the longest event line that is read. Longer lines (a command
	// that printed a huge output) are skipped; they hold nothing Arbor needs.
	maxLine = 4 << 20
	// maxReply is the longest final message that is kept.
	maxReply = 1 << 20
)

// event is the part of one JSON line from "codex exec --json" that Arbor
// reads. Every other field is ignored, so new fields in a later Codex do no
// harm.
type event struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"` // a top-level "error" event
	Error    struct {
		Message string `json:"message"`
	} `json:"error"` // a "turn.failed" event
	Item struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Message string `json:"message"`
	} `json:"item"`
}

// eventLog reads Codex's standard output as it arrives. It is an io.Writer:
// the program's output is written into it, and it picks out the thread id and
// the final message line by line. It keeps nothing else, so a long run costs
// no memory.
type eventLog struct {
	threadID  string
	text      string // the last agent message
	events    int    // how many lines were valid events
	failed    bool   // a turn.failed event was seen
	failure   string // what Codex said went wrong
	lastError string // the latest top-level error, used when there is no turn.failed text

	partial []byte // the start of a line that has not ended yet
	skip    bool   // the current line was too long and is being skipped
}

// Write takes a chunk of output. A chunk may hold several lines, or only part
// of one.
func (l *eventLog) Write(p []byte) (int, error) {
	rest := p
	for len(rest) > 0 {
		i := bytes.IndexByte(rest, '\n')
		if i < 0 {
			l.addPartial(rest)
			break
		}
		l.addPartial(rest[:i])
		l.finishLine()
		rest = rest[i+1:]
	}
	return len(p), nil // always report everything as written
}

// addPartial adds bytes to the current line, unless it is already too long.
func (l *eventLog) addPartial(b []byte) {
	if l.skip {
		return
	}
	if len(l.partial)+len(b) > maxLine {
		l.partial, l.skip = nil, true
		return
	}
	l.partial = append(l.partial, b...)
}

// finishLine reads the line collected so far and starts a new one.
func (l *eventLog) finishLine() {
	line := bytes.TrimSpace(l.partial)
	l.partial = l.partial[:0]
	skipped := l.skip
	l.skip = false
	if skipped || len(line) == 0 {
		return
	}
	l.read(line)
}

// flush reads a last line that had no newline at its end.
func (l *eventLog) flush() { l.finishLine() }

// read applies one event line. A line that is not JSON is ignored.
func (l *eventLog) read(line []byte) {
	var ev event
	if err := json.Unmarshal(line, &ev); err != nil || ev.Type == "" {
		return
	}
	l.events++
	switch ev.Type {
	case "thread.started":
		if ev.ThreadID != "" {
			l.threadID = ev.ThreadID
		}
	case "item.completed":
		l.readItem(ev)
	case "turn.failed":
		l.failed = true
		if msg := strings.TrimSpace(ev.Error.Message); msg != "" {
			l.failure = msg
		}
	case "error":
		if msg := strings.TrimSpace(ev.Message); msg != "" {
			l.lastError = msg
		}
	}
}

// readItem handles a finished item: the last agent message is the reply.
func (l *eventLog) readItem(ev event) {
	switch ev.Item.Type {
	case "agent_message":
		l.text = capText(ev.Item.Text)
	case "error":
		if msg := strings.TrimSpace(ev.Item.Message); msg != "" {
			l.lastError = msg
		}
	}
}

// capText cuts a reply to maxReply bytes.
func capText(s string) string {
	if len(s) > maxReply {
		return strings.ToValidUTF8(s[:maxReply], "")
	}
	return s
}

// message is what Codex said went wrong, or "" when its events said nothing.
func (l *eventLog) message() string {
	if l.failure != "" {
		return stripEscapes(l.failure)
	}
	return stripEscapes(l.lastError)
}
