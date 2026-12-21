package pipeline

import (
	"strings"
	"testing"
	"time"
)

func TestHandoffResultWords(t *testing.T) {
	for text, want := range map[string]bool{
		"CLEAN #12":                    true,
		"clean: no findings on #389":   true,
		"FINDINGS #12, see the report": true,
		"Review #12 at 9f3c2ab: clean": true,
		"Test #390 at 9f3c2ab":         false,
		"thanks, looks good":           false,
		"":                             false,
	} {
		if got := HandoffResult(text); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

func TestStatusListsASpecialistsResultOnce(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	f := StatusFacts{Now: now, Projects: []Project{{ID: "p1", Name: "webapp"}},
		Looked: map[string]time.Time{"p1": now.Add(-time.Hour)},
		Handed: []HandedResult{
			{ProjectID: "p1", From: "tester", Text: "CLEAN #12", At: now.Add(-10 * time.Minute)},
			{ProjectID: "p1", From: "tester", Text: "CLEAN #12", At: now.Add(-10 * time.Minute)},
			{ProjectID: "p1", From: "lead-a", Text: "Test #12 at abc", At: now.Add(-20 * time.Minute)},
			{ProjectID: "p1", From: "tester", Text: "FINDINGS #11", At: now.Add(-2 * time.Hour)},
		}}
	s := BuildStatus(f)
	var texts []string
	for _, d := range s.Done {
		texts = append(texts, d.Text)
	}
	if strings.Join(texts, " | ") != "tester: CLEAN #12" || s.Results != 1 {
		t.Errorf("done %q, results %d", texts, s.Results)
	}
}
