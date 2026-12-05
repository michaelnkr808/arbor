package tokens

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// asked? detection: synthetic tails, invented text.

func asstText(ago time.Duration, blocks string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"content":[%s],"usage":{"input_tokens":2,"cache_creation_input_tokens":10,"cache_read_input_tokens":20}}}`, ts(ago), blocks)
}

func userLine(ago time.Duration) string {
	return fmt.Sprintf(`{"type":"user","timestamp":"%s","message":{"role":"user","content":"ok"}}`, ts(ago))
}

func txt(s string) string { return `{"type":"text","text":"` + s + `"}` }

func TestAskedDetection(t *testing.T) {
	cases := []struct {
		name, tail string
		want       bool
	}{
		{"question", asstText(time.Minute, txt("Should the file be b.txt or c.txt?")) + "\n", true},
		{"question in brackets and a space", asstText(time.Minute, txt("Ship it (yes?) ")) + "\n", true},
		{"statement", asstText(time.Minute, txt("All done.")) + "\n", false},
		{"question then a statement", asstText(time.Minute, txt("Why? Because.")) + "\n", false},
		{"ends on a tool call", asstText(time.Minute, txt("Shall I?")+`,{"type":"tool_use","id":"t","name":"Bash","input":{}}`) + "\n", false},
		{"user answered after", asstText(time.Minute, txt("Which one?")) + "\n" + userLine(time.Second) + "\n", false},
		{"housekeeping after is fine", asstText(time.Minute, txt("Which one?")) + "\n" + housekeeping, true},
		{"an older question is not the last message", asstText(time.Hour, txt("Which one?")) + "\n" + asstText(time.Minute, txt("Done.")) + "\n", false},
		{"no content", asst(time.Minute, 1, 1, 1, 1, 0) + "\n", false},
	}
	for _, c := range cases {
		f, ok := ReadClaude(write(t, c.tail))
		if !ok || f.Asked != c.want {
			t.Errorf("%s: asked=%v ok=%v, want %v", c.name, f.Asked, ok, c.want)
		}
	}
}

func TestAskedReadsOnlyTheTail(t *testing.T) {
	// A big file whose head holds a question: only the tail is read, and the
	// last message there decides.
	var b strings.Builder
	b.WriteString(asstText(time.Hour, txt("Old question?")) + "\n")
	pad := asstText(time.Hour, txt(strings.Repeat("x", 200))) + "\n"
	for b.Len() < 3*FirstWindow {
		b.WriteString(pad)
	}
	b.WriteString(asstText(time.Minute, txt("Done.")) + "\n")
	if f, ok := ReadClaude(write(t, b.String())); !ok || f.Asked {
		t.Fatalf("got %+v %v", f, ok)
	}
	b.WriteString(asstText(time.Second, txt("And now?")) + "\n")
	if f, ok := ReadClaude(write(t, b.String())); !ok || !f.Asked {
		t.Fatalf("got %+v %v", f, ok)
	}
}
