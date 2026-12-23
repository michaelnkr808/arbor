package tokens

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"time"
)

func EndsAsking(text string) bool {
	text = strings.TrimRight(text, " \t\r\n\"'`)]}*_>")
	return strings.HasSuffix(text, "?") || strings.HasSuffix(text, "？")
}

func CodexAsked(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	asked := false
	scanTail(f, st.Size(), time.Now(), func(line []byte, _ time.Time) (Figure, bool, bool) {
		if text, ok := codexAssistantText(line); ok {
			asked = EndsAsking(text)
			return Figure{}, false, true
		}
		return Figure{}, false, codexUserMessage(line)
	}, func() { asked = false })
	return asked
}

func codexUserMessage(line []byte) bool {
	if !bytes.Contains(line, codexResponseItem) {
		return false
	}
	var rec struct {
		Type    string `json:"type"`
		Payload struct {
			Type string `json:"type"`
			Role string `json:"role"`
		} `json:"payload"`
	}
	return json.Unmarshal(line, &rec) == nil && rec.Type == "response_item" && rec.Payload.Type == "message" && rec.Payload.Role == "user"
}
