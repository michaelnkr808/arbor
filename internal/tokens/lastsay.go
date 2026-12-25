package tokens

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"time"
)

// LastCodexText is the text of the newest assistant message in a Codex rollout
// file, and false when the tail holds none.
//
// The idea in plain words: Codex writes everything the agent says into a
// rollout file, one JSON line per message. The preview wants the agent's last
// words, so this walks the end of the file backwards and takes the first
// assistant message it meets. It reads only the tail (like ReadCodex), opens
// the file read only, and calls no model.
func LastCodexText(path string) (string, bool) {
	text, _, ok := LastCodexSaid(path)
	return text, ok
}

func LastCodexSaid(path string) (string, time.Time, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", time.Time{}, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", time.Time{}, false
	}
	var text string
	var at time.Time
	var found bool
	match := func(line []byte, _ time.Time) (Figure, bool, bool) {
		if t, ok := codexAssistantText(line); ok {
			text, at, found = t, lineTime(line), true
			return Figure{}, false, true
		}
		return Figure{}, false, false
	}
	scanTail(f, st.Size(), time.Now(), match, func() { text, at, found = "", time.Time{}, false })
	return text, at, found
}

func lineTime(line []byte) time.Time {
	var rec struct {
		Timestamp time.Time `json:"timestamp"`
	}
	if json.Unmarshal(line, &rec) != nil {
		return time.Time{}
	}
	return rec.Timestamp
}

var (
	codexResponseItem = []byte(`"response_item"`)
	codexAssistant    = []byte(`"assistant"`)
)

// codexAssistantText is the text of one rollout line when it is an assistant
// message that has text. Tool calls, reasoning and user lines give false.
func codexAssistantText(line []byte) (string, bool) {
	if !bytes.Contains(line, codexResponseItem) || !bytes.Contains(line, codexAssistant) {
		return "", false
	}
	var rec struct {
		Type    string `json:"type"`
		Payload struct {
			Type    string `json:"type"`
			Role    string `json:"role"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &rec) != nil || rec.Type != "response_item" ||
		rec.Payload.Type != "message" || rec.Payload.Role != "assistant" {
		return "", false
	}
	var parts []string
	for _, c := range rec.Payload.Content {
		if c.Type == "output_text" && strings.TrimSpace(c.Text) != "" {
			parts = append(parts, strings.TrimSpace(c.Text))
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "\n\n"), true
}

// LastClaudeText is the text of a Claude transcript's newest assistant message
// that has any, skipping messages that are only tool calls, so a busy agent
// still shows what it last said. It reads only the
// tail, read only. One message can span several lines (text, tool call, text);
// its text blocks are joined in order.
func LastClaudeText(path string) (string, bool) {
	text, _, ok := LastClaudeSaid(path)
	return text, ok
}

func LastClaudeSaid(path string) (string, time.Time, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", time.Time{}, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", time.Time{}, false
	}
	var newest time.Time
	var texts []string // newest first
	var msgID string
	var have bool
	match := func(line []byte, _ time.Time) (Figure, bool, bool) {
		if !bytes.Contains(line, claudeAssistant) {
			return Figure{}, false, false
		}
		var rec textRec
		if json.Unmarshal(line, &rec) != nil || rec.Type != "assistant" {
			return Figure{}, false, false
		}
		if have && rec.Message.ID != msgID {
			return Figure{}, false, true // the line of an earlier message
		}
		if t := assistantTexts(rec.Message.Content); t != "" {
			if !have {
				newest = lineTime(line)
			}
			have, msgID = true, rec.Message.ID
			texts = append(texts, t)
		}
		return Figure{}, false, false
	}
	scanTail(f, st.Size(), time.Now(), match, func() { texts, msgID, have, newest = nil, "", false, time.Time{} })
	if len(texts) == 0 {
		return "", time.Time{}, false
	}
	for i, j := 0, len(texts)-1; i < j; i, j = i+1, j-1 {
		texts[i], texts[j] = texts[j], texts[i]
	}
	return strings.Join(texts, "\n\n"), newest, true
}
