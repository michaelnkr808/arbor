package convsearch

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/ui"
)

const (
	RoleUser    = "user"
	RoleAgent   = "agent"
	RoleMessage = "message"
)

const (
	KindSaid     = "said"
	KindTool     = "tool"
	KindThinking = "thinking"
)

type message struct {
	role, kind string
	text       string
}

type lineInfo struct {
	at        time.Time
	cwd       string
	sidechain bool
}

type claudeLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Cwd       string `json:"cwd"`
	IsMeta    bool   `json:"isMeta"`
	Sidechain bool   `json:"isSidechain"`
	Compact   bool   `json:"isCompactSummary"`
	Message   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type claudeBlock struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Thinking string          `json:"thinking"`
	Content  json.RawMessage `json:"content"`
}

var notTyped = []string{"<command-name>", "<command-message>", "<local-command", "<task-notification", "<system-reminder", "[Request interrupted"}

func parseClaude(raw []byte, o *Options) ([]message, lineInfo, bool) {
	var rec claudeLine
	if json.Unmarshal(raw, &rec) != nil {
		return nil, lineInfo{}, false
	}
	info := lineInfo{at: parseTime(rec.Timestamp), cwd: rec.Cwd, sidechain: rec.Sidechain}
	if rec.Type != "user" && rec.Type != "assistant" {
		return nil, info, true
	}
	var plain string
	if json.Unmarshal(rec.Message.Content, &plain) == nil {
		if rec.Type == "assistant" {
			return []message{{RoleAgent, KindSaid, plain}}, info, true
		}
		if m, ok := typed(rec, plain); ok {
			return []message{m}, info, true
		}
		return nil, info, true
	}
	var blocks []claudeBlock
	if json.Unmarshal(rec.Message.Content, &blocks) != nil {
		return nil, info, true
	}
	var out []message
	var said []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			said = append(said, b.Text)
		case "thinking":
			if o.Thinking && strings.TrimSpace(b.Thinking) != "" {
				out = append(out, message{RoleAgent, KindThinking, b.Thinking})
			}
		case "tool_result":
			if o.ToolOutput {
				if t := blockText(b.Content); strings.TrimSpace(t) != "" {
					out = append(out, message{RoleAgent, KindTool, t})
				}
			}
		}
	}
	if len(said) > 0 {
		text := strings.Join(said, "\n")
		if rec.Type == "assistant" {
			out = append(out, message{RoleAgent, KindSaid, text})
		} else if m, ok := typed(rec, text); ok {
			out = append(out, m)
		}
	}
	return out, info, true
}

func typed(rec claudeLine, text string) (message, bool) {
	if rec.IsMeta || rec.Compact {
		return message{}, false
	}
	t := strings.TrimSpace(text)
	if t == "" {
		return message{}, false
	}
	for _, p := range notTyped {
		if strings.HasPrefix(t, p) {
			return message{}, false
		}
	}
	if strings.HasPrefix(t, "<cross-session-message") {
		return message{RoleMessage, KindSaid, text}, true
	}
	return message{RoleUser, KindSaid, text}, true
}

func blockText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []claudeBlock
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

type codexLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Summary []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"summary"`
		Output json.RawMessage `json:"output"`
	} `json:"payload"`
}

var codexNotTyped = []string{"<environment_context>", "<user_instructions>", "# AGENTS.md instructions", "<turn_aborted>"}

func parseCodex(raw []byte, o *Options) ([]message, lineInfo, bool) {
	var rec codexLine
	if json.Unmarshal(raw, &rec) != nil {
		return nil, lineInfo{}, false
	}
	info := lineInfo{at: parseTime(rec.Timestamp)}
	if rec.Type != "response_item" {
		return nil, info, true
	}
	p := rec.Payload
	switch p.Type {
	case "message":
		var parts []string
		for _, c := range p.Content {
			if c.Type == "input_text" || c.Type == "output_text" || c.Type == "text" {
				parts = append(parts, c.Text)
			}
		}
		text := strings.Join(parts, "\n")
		t := strings.TrimSpace(text)
		if t == "" {
			return nil, info, true
		}
		switch p.Role {
		case "assistant":
			return []message{{RoleAgent, KindSaid, text}}, info, true
		case "user":
			for _, pre := range codexNotTyped {
				if strings.HasPrefix(t, pre) {
					return nil, info, true
				}
			}
			return []message{{RoleUser, KindSaid, text}}, info, true
		}
	case "reasoning":
		if o.Thinking {
			var parts []string
			for _, s := range p.Summary {
				parts = append(parts, s.Text)
			}
			if t := strings.Join(parts, "\n"); strings.TrimSpace(t) != "" {
				return []message{{RoleAgent, KindThinking, t}}, info, true
			}
		}
	case "function_call_output", "custom_tool_call_output":
		if o.ToolOutput {
			var s string
			if json.Unmarshal(p.Output, &s) != nil {
				s = string(p.Output)
			}
			if strings.TrimSpace(s) != "" {
				return []message{{RoleAgent, KindTool, s}}, info, true
			}
		}
	}
	return nil, info, true
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

var pasteTag = regexp.MustCompile(`</?pasted_content(?:[ \t]+[A-Za-z_][A-Za-z0-9_-]{0,30}="[^"\n>]{0,100}"){0,4}[ \t]*>`)

func cleanText(s string) string {
	s = pasteTag.ReplaceAllString(s, " ")
	return ui.OneLine(strings.ToValidUTF8(s, string(utf8.RuneError)))
}
