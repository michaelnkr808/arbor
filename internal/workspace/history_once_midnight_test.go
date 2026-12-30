package workspace

import (
	"testing"
	"time"
)

func TestAppendHistoryOnceSkipsALineWrittenAcrossMidnight(t *testing.T) {
	midnight := time.Date(2026, 3, 11, 0, 0, 0, 0, time.Local)
	for name, at := range map[string][2]time.Duration{"the earlier end first": {-time.Second, time.Second}, "the later end first": {time.Second, -time.Second}} {
		home := t.TempDir()
		a, b := Open(home), Open(home)
		seen := midnight.Add(-time.Minute)
		end := HistoryRecord{Name: "duo", Conversation: "c1", Started: midnight.Add(-time.Hour), Ended: midnight.Add(at[0]), HowItEnded: EndedFinished}
		if ok, err := a.AppendHistoryOnce(end, seen); err != nil || !ok {
			t.Fatalf("%s: first window: written %v, %v", name, ok, err)
		}
		end.Ended = midnight.Add(at[1])
		if ok, err := b.AppendHistoryOnce(end, seen); err != nil || ok {
			t.Errorf("%s: second window wrote the same end again: written %v, %v", name, ok, err)
		}
	}
}
