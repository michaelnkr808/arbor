package workspace

import (
	"testing"
	"time"
)

func TestTheDayOfANudgeCountsFromTheTryThatTypedIt(t *testing.T) {
	const key, day, retry = "p1/boss", 24 * time.Hour, 2 * time.Minute
	for name, refused := range map[string]func(*Workspace, string, time.Time) error{
		"a draft in the box": (*Workspace).HoldLeadNudge,
		"a failed try":       (*Workspace).FailLeadNudge,
	} {
		w, now := Open(t.TempDir()), time.Now()
		claim := func(later time.Duration, want bool) {
			t.Helper()
			if ok, err := w.ClaimLeadNudge(key, now.Add(later), day, retry); ok != want || err != nil {
				t.Errorf("%s: a claim after %v: %v %v", name, later, ok, err)
			}
		}
		claim(0, true)
		if err := refused(w, key, now); err != nil {
			t.Fatal(err)
		}
		claim(9*time.Hour, true)
		if err := w.RecordLeadNudge(key, now.Add(9*time.Hour), now.Add(-3*day)); err != nil {
			t.Fatal(err)
		}
		claim(day+time.Minute, false)
		claim(33*time.Hour-time.Minute, false)
		claim(33*time.Hour+time.Minute, true)
	}
}
