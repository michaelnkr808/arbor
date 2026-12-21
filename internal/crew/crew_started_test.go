package crew

import (
	"strings"
	"testing"
	"time"
)

func TestARunningWorkerKnowsWhenItStarted(t *testing.T) {
	l := newLead(t)
	l.write("agent-sss.meta.json", runningMeta)
	first := jsonLine(t, map[string]any{"type": "user", "timestamp": stamp(5), "message": map[string]any{"content": "do the thing"}})
	l.write("agent-sss.jsonl", first+jsonLine(t, map[string]any{"type": "assistant", "timestamp": stamp(60), "message": map[string]any{"content": []any{}}}))
	got := l.read()
	if len(got.Workers) != 1 || !got.Workers[0].Started.Equal(t0.Add(5*time.Second)) {
		t.Fatalf("workers %+v, want a start at %v", got.Workers, t0.Add(5*time.Second))
	}
}

func TestABigTranscriptReadsItsStartFromTheHeadOnce(t *testing.T) {
	l := newLead(t)
	l.write("agent-bbb.meta.json", runningMeta)
	first := jsonLine(t, map[string]any{"type": "user", "timestamp": stamp(7), "message": map[string]any{"content": "go"}})
	filler := jsonLine(t, map[string]any{"type": "user", "message": map[string]any{"content": strings.Repeat("y", 1000)}})
	l.write("agent-bbb.jsonl", first+strings.Repeat(filler, 700))
	r := NewReader(l.home)
	got := r.Lead(sid, l.cwd)
	if !got.Workers[0].Started.Equal(t0.Add(7 * time.Second)) {
		t.Fatalf("start %v", got.Workers[0].Started)
	}
	if r.BytesRead() > maxTail+maxMeta+maxHead {
		t.Errorf("read %d bytes", r.BytesRead())
	}
	l.write("agent-bbb.jsonl", first+strings.Repeat(filler, 701))
	before := r.Reads()
	got = r.Lead(sid, l.cwd)
	if r.Reads() != before+1 || !got.Workers[0].Started.Equal(t0.Add(7*time.Second)) {
		t.Errorf("a grown transcript read its head again (%d reads) or lost the start %v", r.Reads()-before, got.Workers[0].Started)
	}
}

func TestATranscriptWithNoTimesHasNoStart(t *testing.T) {
	l := newLead(t)
	l.write("agent-nnn.meta.json", runningMeta)
	l.write("agent-nnn.jsonl", userRecord(t))
	if got := l.read(); len(got.Workers) != 1 || !got.Workers[0].Started.IsZero() {
		t.Errorf("workers %+v", got.Workers)
	}
}
