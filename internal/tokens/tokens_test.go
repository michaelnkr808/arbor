package tokens

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// All sample lines are invented, with the documented shape and no real text.

func ts(ago time.Duration) string {
	return time.Now().Add(-ago).UTC().Format("2006-01-02T15:04:05.000Z")
}

func asst(ago time.Duration, in, create, read, h1, m5 int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"%s","isSidechain":false,"message":{"id":"msg_x","usage":{"input_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d,"output_tokens":6,"cache_creation":{"ephemeral_1h_input_tokens":%d,"ephemeral_5m_input_tokens":%d}}}}`,
		ts(ago), in, create, read, h1, m5)
}

func asstNoTTL(ago time.Duration) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"usage":{"input_tokens":2,"cache_creation_input_tokens":10,"cache_read_input_tokens":20}}}`, ts(ago))
}

func compact(ago time.Duration, post string) string {
	return fmt.Sprintf(`{"type":"system","subtype":"compact_boundary","timestamp":"%s","compactMetadata":{"preTokens":90000%s}}`, ts(ago), post)
}

const housekeeping = `{"type":"last-prompt","lastPrompt":"x"}` + "\n" + `{"type":"mode","mode":"auto"}` + "\n"

func codexCount(ago time.Duration, last, window int) string {
	return fmt.Sprintf(`{"timestamp":"%s","ordinal":1,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":999999},"last_token_usage":{"input_tokens":%d,"cached_input_tokens":5},"model_context_window":%d}}}`,
		ts(ago), last, window)
}

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestClaudeSum(t *testing.T) {
	// Split reply lines share usage; housekeeping follows; an earlier reply is older.
	p := write(t, asst(time.Hour, 1, 1, 1, 1, 0)+"\n"+asst(time.Minute, 2, 21260, 16641, 21260, 0)+"\n"+asst(time.Minute, 2, 21260, 16641, 21260, 0)+"\n"+housekeeping)
	f, ok := ReadClaude(p)
	if !ok || f.Tokens != 37903 || f.Window != 0 || f.Compacted {
		t.Fatalf("got %+v %v", f, ok)
	}
	if f.Text() != "38k" {
		t.Fatalf("text %q", f.Text())
	}
}

func TestClaudeSkipsZeroUsage(t *testing.T) {
	p := write(t, asst(time.Minute, 5, 5, 5, 1, 0)+"\n"+asst(time.Second, 0, 0, 0, 0, 0)+"\n")
	if f, ok := ReadClaude(p); !ok || f.Tokens != 15 {
		t.Fatalf("got %+v %v", f, ok)
	}
}

func TestCodexPercent(t *testing.T) {
	p := write(t, codexCount(time.Hour, 100, 1000)+"\n"+codexCount(time.Minute, 25840, 258400)+"\n"+
		fmt.Sprintf(`{"timestamp":"%s","type":"event_msg","payload":{"type":"token_count","info":null}}`, ts(time.Second))+"\n")
	f, ok := ReadCodex(p)
	if !ok || f.Tokens != 25840 || f.Window != 258400 {
		t.Fatalf("got %+v %v", f, ok)
	}
	if pct, _ := f.Percent(); pct != 10 || f.Text() != "10%" {
		t.Fatalf("percent %d %q", pct, f.Text())
	}
}

func TestCodexNoTokenCount(t *testing.T) {
	p := write(t, `{"timestamp":"`+ts(0)+`","type":"session_meta","payload":{}}`+"\n")
	if f, ok := ReadCodex(p); ok {
		t.Fatalf("want nothing, got %+v", f)
	}
}

func TestCompactedWithPostTokens(t *testing.T) {
	p := write(t, asst(time.Hour, 1, 90000, 0, 1, 0)+"\n"+compact(time.Minute, `,"postTokens":12152`)+"\n"+housekeeping)
	f, ok := ReadClaude(p)
	if !ok || f.Tokens != 12152 || !f.Compacted {
		t.Fatalf("got %+v %v", f, ok)
	}
	if f.Cold(time.Now().Add(100 * time.Hour)) {
		t.Fatal("a compacted figure carries no cold mark")
	}
}

func TestCompactedWithoutPostTokens(t *testing.T) {
	p := write(t, asst(time.Hour, 1, 90000, 0, 1, 0)+"\n"+compact(time.Minute, "")+"\n")
	if f, ok := ReadClaude(p); ok {
		t.Fatalf("want nothing, got %+v", f)
	}
}

func TestNewerReplyReplacesCompacted(t *testing.T) {
	p := write(t, compact(time.Hour, `,"postTokens":12152`)+"\n"+asst(time.Minute, 1, 100, 200, 100, 0)+"\n")
	f, ok := ReadClaude(p)
	if !ok || f.Tokens != 301 || f.Compacted {
		t.Fatalf("got %+v %v", f, ok)
	}
}

func TestColdMarkTTL(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		line string
		want bool
	}{
		{"1h recorded, 30m idle", asst(30*time.Minute, 1, 1, 1, 1, 0), false},
		{"1h recorded, 70m idle", asst(70*time.Minute, 1, 1, 1, 1, 0), true},
		{"5m recorded, 3m idle", asst(3*time.Minute, 1, 1, 1, 0, 1), false},
		{"5m recorded, 10m idle", asst(10*time.Minute, 1, 1, 1, 0, 1), true},
		{"missing, 3m idle", asstNoTTL(3 * time.Minute), false},
		{"missing, 10m idle", asstNoTTL(10 * time.Minute), true},
	}
	for _, c := range cases {
		f, ok := ReadClaude(write(t, c.line+"\n"))
		if !ok {
			t.Fatalf("%s: no figure", c.name)
		}
		if got := f.Cold(now); got != c.want {
			t.Errorf("%s: cold=%v want %v (ttl %v)", c.name, got, c.want, f.CacheTTL)
		}
	}
	// The line's own time counts, not the file's modified time.
	p := write(t, asst(2*time.Hour, 1, 1, 1, 1, 0)+"\n")
	if f, _ := ReadClaude(p); !f.Cold(time.Now()) {
		t.Fatal("old line in a fresh file must be cold")
	}
	// Codex: one hour.
	for _, c := range []struct {
		ago  time.Duration
		want bool
	}{{30 * time.Minute, false}, {90 * time.Minute, true}} {
		f, _ := ReadCodex(write(t, codexCount(c.ago, 10, 100)+"\n"))
		if f.Cold(time.Now()) != c.want {
			t.Errorf("codex %v: cold=%v", c.ago, !c.want)
		}
	}
}

func TestHalfWrittenLastLine(t *testing.T) {
	whole := asst(time.Minute, 1, 100, 200, 100, 0)
	half := asst(time.Second, 9, 9000, 9000, 9000, 0)
	// The half line is a complete JSON object with no newline: still ignored.
	p := write(t, whole+"\n"+half)
	if f, ok := ReadClaude(p); !ok || f.Tokens != 301 {
		t.Fatalf("got %+v %v", f, ok)
	}
	p = write(t, whole+"\n"+half[:len(half)/2])
	if f, ok := ReadClaude(p); !ok || f.Tokens != 301 {
		t.Fatalf("cut: got %+v %v", f, ok)
	}
	// Only a half line: nothing.
	if _, ok := ReadClaude(write(t, half[:len(half)/2])); ok {
		t.Fatal("want nothing")
	}
}

func TestUndecodableLinesSkipped(t *testing.T) {
	bad := `{"type":"assistant","timestamp":"` + ts(0) + `","message":{"usage":{"input_tokens":"oops"}}`
	p := write(t, asst(time.Minute, 1, 100, 200, 100, 0)+"\n"+bad+"\n"+"not json at all \"type\":\"assistant\"\n\n"+housekeeping)
	if f, ok := ReadClaude(p); !ok || f.Tokens != 301 {
		t.Fatalf("got %+v %v", f, ok)
	}
}

func TestNoUsageLineShowsNothing(t *testing.T) {
	p := write(t, housekeeping+`{"type":"user","timestamp":"`+ts(0)+`"}`+"\n")
	if f, ok := ReadClaude(p); ok {
		t.Fatalf("got %+v", f)
	}
	if _, ok := ReadClaude(filepath.Join(t.TempDir(), "missing.jsonl")); ok {
		t.Fatal("missing file")
	}
	if _, ok := ReadClaude(write(t, "")); ok {
		t.Fatal("empty file")
	}
}

func TestBadOrFutureTimestampShowsNothing(t *testing.T) {
	p := write(t, regexp.MustCompile(`"timestamp":"[^"]*"`).ReplaceAllString(asst(0, 1, 1, 1, 1, 0), `"timestamp":"not a time"`)+"\n")
	if _, ok := ReadClaude(p); ok {
		t.Fatal("bad time")
	}
	p = write(t, asst(-time.Hour, 1, 1, 1, 1, 0)+"\n")
	if _, ok := ReadClaude(p); ok {
		t.Fatal("future time")
	}
}

type countingReader struct {
	f     *os.File
	bytes int64
}

func (c *countingReader) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.f.ReadAt(p, off)
	c.bytes += int64(n)
	return n, err
}

func TestLargeFileOnlyTailRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big.jsonl")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	filler := `{"type":"user","message":{"content":"` + strings.Repeat("x", 4000) + `"}}` + "\n"
	for i := 0; i < 10000; i++ { // about 40 MB
		if _, err := f.WriteString(filler); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.WriteString(asst(time.Minute, 1, 100, 200, 100, 0) + "\n" + housekeeping); err != nil {
		t.Fatal(err)
	}
	f.Close()

	rf, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer rf.Close()
	st, _ := rf.Stat()
	if st.Size() < 30<<20 {
		t.Fatalf("sample only %d bytes", st.Size())
	}
	cr := &countingReader{f: rf}
	fig, ok := scanTail(cr, st.Size(), time.Now(), claudeLine)
	if !ok || fig.Tokens != 301 {
		t.Fatalf("got %+v %v", fig, ok)
	}
	if cr.bytes > FirstWindow {
		t.Fatalf("read %d bytes of %d", cr.bytes, st.Size())
	}

	// No usage line anywhere: gives up after the largest window, never the whole file.
	cr = &countingReader{f: rf}
	if _, ok := scanTail(cr, st.Size(), time.Now(), func([]byte, time.Time) (Figure, bool, bool) { return Figure{}, false, false }); ok {
		t.Fatal("want nothing")
	}
	if cr.bytes > 2*MaxWindow { // all doubled windows together: 256K..8M is under 16 MB
		t.Fatalf("read %d bytes of %d", cr.bytes, st.Size())
	}

	start := time.Now()
	if _, ok := ReadClaude(p); !ok || time.Since(start) > time.Second {
		t.Fatalf("slow or missing: %v", time.Since(start))
	}
}

func TestLineLongerThanFirstWindow(t *testing.T) {
	huge := `{"type":"user","message":{"content":"` + strings.Repeat("y", 400<<10) + `"}}`
	// The reply sits before a line longer than the first window.
	p := write(t, strings.Repeat(huge+"\n", 2)+asst(time.Minute, 1, 100, 200, 100, 0)+"\n"+huge+"\n"+huge+"\n")
	if f, ok := ReadClaude(p); !ok || f.Tokens != 301 {
		t.Fatalf("got %+v %v", f, ok)
	}
}

func TestCacheReadsOnlyOnChange(t *testing.T) {
	p := write(t, asst(time.Minute, 1, 100, 200, 100, 0)+"\n")
	var c Cache
	reads := 0
	read := func(path string) (Figure, bool) { reads++; return ReadClaude(path) }
	for i := 0; i < 3; i++ {
		if f, ok := c.Figure(p, read); !ok || f.Tokens != 301 {
			t.Fatalf("got %+v %v", f, ok)
		}
	}
	if reads != 1 {
		t.Fatalf("reads %d", reads)
	}
	if err := os.WriteFile(p, []byte(asst(time.Minute, 1, 100, 300, 100, 0)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if f, _ := c.Figure(p, read); f.Tokens != 401 || reads != 2 {
		t.Fatalf("got %+v reads %d", f, reads)
	}
}

func TestCount(t *testing.T) {
	for in, want := range map[int]string{950: "950", 37903: "38k", 999_499: "999k", 999_500: "1.0M", 1_200_000: "1.2M"} {
		if got := Count(in); got != want {
			t.Errorf("Count(%d)=%q want %q", in, got, want)
		}
	}
}

func briefText(ago time.Duration, id, text string) string {
	b, _ := json.Marshal(text)
	return fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"id":"%s","content":[{"type":"text","text":%s}]}}`, ts(ago), id, b)
}

func briefTool(ago time.Duration, id string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"id":"%s","content":[{"type":"tool_use","name":"Read"}]}}`, ts(ago), id)
}
