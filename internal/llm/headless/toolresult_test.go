package headless

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/llm"
)

func TestToolResultEvents(t *testing.T) {
	long := strings.Repeat("é", maxResultChars+50) // multi-byte on purpose
	lines := []string{
		initOK, msgStart,
		`{"type":"user","message":{"content":[` +
			`{"type":"tool_result","tool_use_id":"a","content":[{"type":"text","text":"line1"},{"type":"image"},{"type":"text","text":"line2"}]},` +
			`{"type":"tool_result","tool_use_id":"b","is_error":true,"content":"no such file"},` +
			`{"type":"tool_result","tool_use_id":"c","content":"` + long + `"},` +
			`{"type":"text","text":"ignored"}]}}`,
		`{"type":"user","message":{"content":"plain text, not a tool result"}}`,
		resultOK,
	}
	f := newFake(t, lines...)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	var results []llm.ToolResult
	for _, e := range evs {
		if e.Kind == llm.EventToolResult {
			results = append(results, e.ToolResult)
		}
	}
	if len(results) != 3 {
		t.Fatalf("got %d tool results, want 3: %+v", len(results), evs)
	}
	if results[0].ToolID != "a" || results[0].Content != "line1\nline2" || results[0].IsError {
		t.Errorf("result a = %+v", results[0])
	}
	if results[1].ToolID != "b" || results[1].Content != "no such file" || !results[1].IsError {
		t.Errorf("result b = %+v", results[1])
	}
	if got := []rune(results[2].Content); len(got) != maxResultChars {
		t.Errorf("long result has %d characters, want it cut to %d", len(got), maxResultChars)
	}
	if last(t, evs).Kind != llm.EventDone {
		t.Errorf("stream did not end in Done")
	}
}

func TestToolUseNameKeepsOtherPrefixes(t *testing.T) {
	// Only Arbor's own prefix is removed; another server's tool keeps its name.
	line := `{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"t","name":"mcp__other__x"}}}`
	stop := `{"type":"stream_event","event":{"type":"content_block_stop","index":1}}`
	f := newFake(t, initOK, msgStart, line, stop, resultOK)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	if evs[0].Kind != llm.EventToolUse || evs[0].ToolUse.Name != "mcp__other__x" || string(evs[0].ToolUse.Input) != "{}" {
		t.Errorf("event = %+v", evs[0])
	}
}
