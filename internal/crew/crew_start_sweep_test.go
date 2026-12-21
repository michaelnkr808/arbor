package crew

import (
	"strings"
	"testing"
	"time"
)

func TestTheStartIsKeptAcrossASweepOfAnUnchangedRound(t *testing.T) {
	l := newLead(t)
	l.write("agent-ccc.meta.json", runningMeta)
	first := jsonLine(t, map[string]any{"type": "user", "timestamp": stamp(3), "message": map[string]any{"content": "go"}})
	filler := jsonLine(t, map[string]any{"type": "user", "message": map[string]any{"content": strings.Repeat("z", 1000)}})
	l.write("agent-ccc.jsonl", first+strings.Repeat(filler, 700))
	r := NewReader(l.home)
	r.Lead(sid, l.cwd)
	r.Sweep()
	r.Lead(sid, l.cwd)
	r.Sweep()
	l.write("agent-ccc.jsonl", first+strings.Repeat(filler, 702))
	before := r.Reads()
	got := r.Lead(sid, l.cwd)
	if r.Reads() != before+1 || !got.Workers[0].Started.Equal(t0.Add(3*time.Second)) {
		t.Errorf("after a sweep the head was read again (%d reads) or the start lost: %v", r.Reads()-before, got.Workers[0].Started)
	}
}
