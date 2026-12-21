package inboxview

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestMergedSearchReachesBackToTheLookButNeverPastToday(t *testing.T) {
	now := time.Date(2026, 5, 6, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		since time.Time
		want  string
	}{
		{time.Time{}, "merged:>=2026-05-06T00:00:00+00:00"},
		{now.Add(-time.Hour), "merged:>=2026-05-06T00:00:00+00:00"},
		{now.Add(-50 * time.Hour), "merged:>=2026-05-04T07:00:00+00:00"},
	} {
		if got := MergedSearchSince(now, c.since); got != c.want {
			t.Errorf("since %v: %q, want %q", c.since, got, c.want)
		}
	}
}

func TestPollAsksForMergesSinceTheLookInOneCallPerRepo(t *testing.T) {
	flow := &flowGH{open: map[string]string{"o/web": "[]", "o/api": "[]"}, merged: map[string]string{"o/web": "[]", "o/api": "[]"}}
	p := flow.poller(true)
	since := t0.Add(-72 * time.Hour)
	p.MergedSince = since
	p.Poll(context.Background(), pollProjects)
	merged := 0
	for _, c := range flow.calls {
		line := strings.Join(c, " ")
		if !strings.Contains(line, "--state merged") {
			continue
		}
		merged++
		if !strings.Contains(line, MergedSearchSince(t0, since)+" --limit 11 ") {
			t.Errorf("merged call %q does not reach back to the look", line)
		}
	}
	if merged != 2 {
		t.Errorf("%d merged calls, want one per repository", merged)
	}
}
