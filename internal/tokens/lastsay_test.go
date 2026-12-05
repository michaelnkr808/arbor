package tokens

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func codexMsg(ago time.Duration, role, text string) string {
	return fmt.Sprintf(`{"timestamp":"%s","type":"response_item","payload":{"type":"message","role":%q,"content":[{"type":"output_text","text":%q}]}}`, ts(ago), role, text)
}

const codexCall = `{"type":"response_item","payload":{"type":"function_call","name":"shell"}}`

func TestLastCodexTextIsTheNewestAssistantMessage(t *testing.T) {
	p := write(t, codexMsg(5*time.Minute, "assistant", "first")+"\n"+codexMsg(3*time.Minute, "user", "a question")+"\n"+
		codexMsg(2*time.Minute, "assistant", "the answer")+"\n"+codexCall+"\n"+codexCount(time.Minute, 100, 1000)+"\n")
	got, ok := LastCodexText(p)
	if !ok || got != "the answer" {
		t.Fatalf("got %q %v", got, ok)
	}
}

func TestLastCodexTextNothingWhenThereIsNoAssistantText(t *testing.T) {
	p := write(t, codexMsg(3*time.Minute, "user", "hi")+"\n"+codexCall+"\n")
	if got, ok := LastCodexText(p); ok {
		t.Fatalf("got %q", got)
	}
	if _, ok := LastCodexText(filepath.Join(t.TempDir(), "none")); ok {
		t.Fatal("a missing file gave text")
	}
}

func TestLastCodexTextReadsOnlyTheTailOfAHugeFile(t *testing.T) {
	pad := strings.Repeat(codexMsg(time.Hour, "user", strings.Repeat("x", 900))+"\n", 4000) // about 3.7 MB
	p := write(t, codexMsg(2*time.Hour, "assistant", "ancient")+"\n"+pad+codexMsg(time.Minute, "assistant", "recent")+"\n")
	if got, ok := LastCodexText(p); !ok || got != "recent" {
		t.Fatalf("got %q %v", got, ok)
	}
	// With the only assistant message outside the tail window cap, nothing is read from the head.
	p = write(t, codexMsg(2*time.Hour, "assistant", "ancient")+"\n"+strings.Repeat(codexMsg(time.Hour, "user", strings.Repeat("x", 900))+"\n", 12000)) // about 11 MB
	if got, ok := LastCodexText(p); ok {
		t.Fatalf("read past the window cap: %q", got)
	}
}

func TestLastClaudeTextTakesTheNewestMessage(t *testing.T) {
	p := write(t, briefText(10*time.Minute, "m1", "old")+"\n"+briefText(time.Minute, "m2", "newest")+"\n"+housekeeping)
	if got, ok := LastClaudeText(p); !ok || got != "newest" {
		t.Fatalf("got %q %v", got, ok)
	}
}

func TestLastClaudeTextSkipsAToolCallOnlyMessage(t *testing.T) {
	p := write(t, briefText(10*time.Minute, "m1", "older reply")+"\n"+briefText(2*time.Minute, "m2", "I am reading the config now.")+"\n"+
		briefTool(time.Minute, "m2")+"\n"+briefTool(30*time.Second, "m3")+"\n"+housekeeping)
	if got, ok := LastClaudeText(p); !ok || got != "I am reading the config now." {
		t.Fatalf("got %q %v", got, ok)
	}
	// only tool calls anywhere: nothing
	p = write(t, briefTool(time.Minute, "m1")+"\n")
	if got, ok := LastClaudeText(p); ok {
		t.Fatalf("got %q", got)
	}
}

func TestCacheTextRereadsOnlyAChangedFile(t *testing.T) {
	p := write(t, codexMsg(time.Minute, "assistant", "one")+"\n")
	reads := 0
	read := func(path string) (string, bool) { reads++; return LastCodexText(path) }
	var c Cache
	for i := 0; i < 3; i++ {
		if got, ok := c.Text(p, read); !ok || got != "one" {
			t.Fatalf("got %q %v", got, ok)
		}
	}
	if reads != 1 {
		t.Errorf("read %d times for an unchanged file", reads)
	}
	c.Keep(map[string]bool{}, map[string]bool{})
	c.Text(p, read)
	if reads != 2 {
		t.Errorf("a forgotten file was not read again: %d", reads)
	}
}
