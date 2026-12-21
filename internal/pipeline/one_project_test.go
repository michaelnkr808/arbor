package pipeline

import (
	"testing"
	"time"
)

func TestStatusForOneProjectCountsOnlyItsOwnDone(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	s := BuildStatus(StatusFacts{
		Now:        now,
		Projects:   []Project{{ID: "a", Name: "webapp", Repo: "o/web"}, {ID: "b", Name: "api"}},
		Looked:     map[string]time.Time{"a": now.Add(-3 * time.Hour), "b": now.Add(-time.Hour)},
		Finished:   []FinishedRun{{ProjectID: "a", Name: "w1", How: "ended", Ended: now.Add(-2 * time.Hour)}, {ProjectID: "b", Name: "w2", How: "ended", Ended: now.Add(-10 * time.Minute)}},
		Merged:     []MergedPR{{Repo: "o/web", Number: 3, ProjectID: "a", MergedAt: now.Add(-time.Hour)}},
		MergedFull: map[string]bool{"o/web": true},
	})
	if len(s.Done) != 3 || s.Runs != 2 || s.Merged != 1 || !s.MergedMore {
		t.Fatalf("every project: %+v", s)
	}
	a, b := s.ForProject("a"), s.ForProject("b")
	if len(a.Done) != 2 || a.Runs != 1 || a.Merged != 1 || !a.MergedMore || !a.Since.Equal(now.Add(-3*time.Hour)) {
		t.Errorf("webapp: %+v", a)
	}
	if len(b.Done) != 1 || b.Done[0].Text != "w2 ended" || b.Runs != 1 || b.Merged != 0 || b.MergedMore || !b.Since.Equal(now.Add(-time.Hour)) {
		t.Errorf("api: %+v", b)
	}
	if n := s.ForProject("none"); len(n.Done) != 0 || n.Runs != 0 {
		t.Errorf("a project with nothing: %+v", n)
	}
}
