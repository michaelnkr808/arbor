package tokens

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

// The catch-up of a Claude agent: where it is at, and what it handed to whom.
//
// The idea in plain words: Claude Code writes a short recap into the agent's
// transcript when you have been away from it, and records every message the
// agent sends to another session (and every one it receives). Arbor reads the
// end of that file, read only, and picks out those few records, so a glance at
// the list tells you what an agent was up to without opening it. Nothing is
// written and no model is asked.

const (
	// catchUpWindow is the most of a file's end the catch-up reads. It is
	// smaller than the figure's cap: a recap or a handoff further back than
	// this is old news, and a busy agent's file is read on every change.
	catchUpWindow = 1 << 20
	// maxHandoffs is how many handoffs are kept in each direction.
	maxHandoffs = 3
	// maxHandoffText is how long a handoff's summary is kept, in runes.
	maxHandoffText = 160
	// maxRecapText is how long a recap is kept, in runes.
	maxRecapText = 400
)

// Handoff is one message between two agents, as one side's transcript shows it.
type Handoff struct {
	ID    string    // the record's uuid, to count a handoff once
	Out   bool      // true: this agent sent it; false: it received it
	Other string    // the other agent's name, as the message gave it (a trailing " [ref]" removed)
	Text  string    // the summary the sender gave, or the first line of the message; never the whole body
	At    time.Time // when the record was written
}

// CatchUp is what a Claude transcript says about where its agent is at.
type CatchUp struct {
	// Recap is Claude Code's latest away summary, with its time. RecapStale
	// says a real prompt of yours came after it, so it no longer describes
	// where the agent is; callers show it only when it is not stale.
	Recap      string
	RecapAt    time.Time
	RecapStale bool
	// Handoffs are the newest first, at most three in each direction.
	Handoffs []Handoff
}

// Empty reports whether the transcript's tail holds nothing to show.
func (c CatchUp) Empty() bool { return c.Recap == "" && len(c.Handoffs) == 0 }

// ReadCatchUp reads the catch-up from the end of a Claude transcript. It reads
// only a bounded tail, opens the file read only, and calls no model. ok is
// false when the file cannot be read or holds neither a recap nor a handoff.
func ReadCatchUp(path string) (CatchUp, bool) {
	f, err := os.Open(path) // read only
	if err != nil {
		return CatchUp{}, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return CatchUp{}, false
	}
	return catchUpTail(f, st.Size(), time.Now())
}

var (
	catchAway   = []byte(`"away_summary"`)
	catchCross  = []byte(`cross-session-message`)
	catchSend   = []byte(`"SendMessage"`)
	catchResult = []byte(`"tool_result"`)
	// attrs picks the attributes of a cross-session-message opening tag.
	catchTag   = regexp.MustCompile(`<cross-session-message\b([^>]*)>`)
	catchAttr  = regexp.MustCompile(`([a-z-]+)="([^"]*)"`)
	catchRef   = regexp.MustCompile(`\s*\[[^\]]*\]\s*$`)
	catchAgent = regexp.MustCompile(`^a[0-9a-f]{6,}$`) // a subagent's id, not a named agent
)

type catchRec struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	UUID      string `json:"uuid"`
	Timestamp string `json:"timestamp"`
	Content   string `json:"content"` // an away summary's text
	IsMeta    bool   `json:"isMeta"`
	Sidechain bool   `json:"isSidechain"`
	Compact   bool   `json:"isCompactSummary"`
	Message   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func catchUpTail(r io.ReaderAt, size int64, now time.Time) (CatchUp, bool) {
	// Only the last catchUpWindow bytes are looked at. A section of the file is
	// handed on as if it were the whole file; its first line is probably cut and
	// then fails to parse, which is the same as being skipped.
	if size > catchUpWindow {
		r, size = io.NewSectionReader(r, size-catchUpWindow, catchUpWindow), catchUpWindow
	}
	var out CatchUp
	var sawPrompt, haveRecap bool
	var in, sent int
	sockets := map[string]string{} // a session's socket address to the name it sent with
	var pending []int              // indexes of handoffs to a socket address, named after the scan
	var socketTo []string
	reset := func() {
		out, sawPrompt, haveRecap, in, sent = CatchUp{}, false, false, 0, 0
		sockets, pending, socketTo = map[string]string{}, nil, nil
	}
	match := func(line []byte, now time.Time) (Figure, bool, bool) {
		at := func(s string) time.Time { t, _ := parseTime(s, now); return t }
		switch {
		case bytes.Contains(line, catchAway):
			if haveRecap {
				return Figure{}, false, false
			}
			var rec catchRec
			if json.Unmarshal(line, &rec) != nil || rec.Type != "system" || rec.Subtype != "away_summary" {
				return Figure{}, false, false
			}
			// Claude Code ends some recaps with a note on how to turn them off.
			content := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rec.Content), "(disable recaps in /config)"))
			if text := catchClip(content, maxRecapText); text != "" {
				out.Recap, out.RecapAt, out.RecapStale, haveRecap = text, at(rec.Timestamp), sawPrompt, true
			}
		case bytes.Contains(line, claudeUser) && !bytes.Contains(line, claudeAssistant):
			if bytes.Contains(line, catchResult) && !bytes.Contains(line, catchCross) {
				break // a tool's result, never a prompt
			}
			var rec catchRec
			if json.Unmarshal(line, &rec) != nil || rec.Type != "user" || rec.Sidechain {
				break
			}
			text := userText(rec.Message.Content)
			if h, ok := crossMessage(text); ok {
				h.ID, h.At = rec.UUID, at(rec.Timestamp)
				if name := socketName(text); name != "" {
					sockets[socketAddr(text)] = name
				}
				if in < maxHandoffs {
					out.Handoffs = append(out.Handoffs, h)
					in++
				}
			} else if !haveRecap && realPrompt(rec, text) {
				sawPrompt = true
			}
		case bytes.Contains(line, claudeAssistant) && bytes.Contains(line, catchSend):
			if sent >= maxHandoffs {
				break
			}
			var rec catchRec
			if json.Unmarshal(line, &rec) != nil || rec.Type != "assistant" || rec.Sidechain {
				break
			}
			for _, h := range sentMessages(rec) {
				h.At = at(rec.Timestamp)
				if strings.HasPrefix(h.Other, "uds:") { // named from the sockets seen in the scan
					pending, socketTo = append(pending, len(out.Handoffs)), append(socketTo, h.Other)
				}
				out.Handoffs = append(out.Handoffs, h)
				sent++
			}
		}
		// A recap and a handoff are enough; so are three of each direction.
		return Figure{}, false, (haveRecap && len(out.Handoffs) > 0) || (in >= maxHandoffs && sent >= maxHandoffs)
	}
	scanTail(r, size, now, match, reset)
	// A handoff addressed to a socket takes the name that socket sent with, when
	// the same tail shows it; otherwise it is not a named agent and is dropped.
	kept := out.Handoffs[:0]
	skip := map[int]bool{}
	for i, idx := range pending {
		if name, ok := sockets[socketTo[i]]; ok {
			out.Handoffs[idx].Other = name
		} else {
			skip[idx] = true
		}
	}
	for i, h := range out.Handoffs {
		if !skip[i] {
			kept = append(kept, h)
		}
	}
	out.Handoffs = kept
	return out, !out.Empty()
}

// userText is the text of a user record's message: the string, or its text blocks.
func userText(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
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

// realPrompt reports whether a user record is something the owner typed: not a
// tool result, a note Claude Code wrote itself, a slash command's echo, a
// notification, or the summary that starts a continued session.
func realPrompt(rec catchRec, text string) bool {
	if rec.IsMeta || rec.Compact {
		return false
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	for _, p := range []string{"<command-name>", "<command-message>", "<local-command", "<task-notification", "<system-reminder", "[Request interrupted"} {
		if strings.HasPrefix(text, p) {
			return false
		}
	}
	return true
}

// crossAttrs are the attributes of the first cross-session-message tag in text.
func crossAttrs(text string) (map[string]string, int, bool) {
	loc := catchTag.FindStringSubmatchIndex(text)
	if loc == nil {
		return nil, 0, false
	}
	attrs := map[string]string{}
	for _, m := range catchAttr.FindAllStringSubmatch(text[loc[2]:loc[3]], -1) {
		attrs[m[1]] = m[2]
	}
	return attrs, loc[1], true
}

// crossMessage is the handoff a user record carries when another session sent
// it. The sender is its from-name; an older form puts a name in from itself.
func crossMessage(text string) (Handoff, bool) {
	attrs, bodyAt, ok := crossAttrs(text)
	if !ok {
		return Handoff{}, false
	}
	name := attrs["from-name"]
	if name == "" && !strings.HasPrefix(attrs["from"], "uds:") {
		name = attrs["from"]
	}
	name = cleanName(name)
	if name == "" {
		return Handoff{}, false
	}
	body := text[bodyAt:]
	if end := strings.Index(body, "</cross-session-message>"); end >= 0 {
		body = body[:end]
	}
	return Handoff{Other: name, Text: firstLine(body, maxHandoffText)}, true
}

// socketName and socketAddr give the sender's address and name of a message
// that has both, so a later "to" that is that address can be named.
func socketName(text string) string {
	attrs, _, _ := crossAttrs(text)
	if !strings.HasPrefix(attrs["from"], "uds:") {
		return ""
	}
	return cleanName(attrs["from-name"])
}

func socketAddr(text string) string {
	attrs, _, _ := crossAttrs(text)
	return attrs["from"]
}

// sentMessages are the handoffs of one assistant record: each SendMessage tool
// call whose recipient could be another named agent. A recipient that is a
// subagent's id, "main", or everyone is not.
func sentMessages(rec catchRec) []Handoff {
	var blocks []struct {
		Type  string `json:"type"`
		Name  string `json:"name"`
		Input struct {
			To      string `json:"to"`
			Summary string `json:"summary"`
			Message any    `json:"message"`
		} `json:"input"`
	}
	if json.Unmarshal(rec.Message.Content, &blocks) != nil {
		return nil
	}
	var out []Handoff
	for _, b := range blocks {
		if b.Type != "tool_use" || b.Name != "SendMessage" {
			continue
		}
		to := strings.TrimSpace(b.Input.To)
		if !strings.HasPrefix(to, "uds:") {
			to = cleanName(to)
		}
		if to == "" || to == "main" || to == "*" || catchAgent.MatchString(to) {
			continue
		}
		text := firstLine(b.Input.Summary, maxHandoffText)
		if text == "" {
			if s, ok := b.Input.Message.(string); ok {
				text = firstLine(s, maxHandoffText)
			}
		}
		out = append(out, Handoff{ID: rec.UUID, Out: true, Other: to, Text: text})
	}
	return out
}

// cleanName is an agent's name without the " [ref]" suffix a message may carry.
func cleanName(s string) string {
	return strings.TrimSpace(catchRef.ReplaceAllString(strings.TrimSpace(s), ""))
}

// firstLine is the first non-empty line of s, on one line, at most max runes.
func firstLine(s string, max int) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return catchClip(l, max)
		}
	}
	return ""
}

// catchClip makes s one line of at most max runes.
func catchClip(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return strings.TrimSpace(string(r[:max])) + "…"
	}
	return s
}
