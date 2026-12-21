package pipeline

import (
	"strings"
	"testing"
	"time"
)

func lookedFacts() StatusFacts {
	f := StatusFacts{
		Now:      statusNow,
		Projects: []Project{{ID: "p1", Name: "web"}, {ID: "p2", Name: "garden"}},
		Finished: []FinishedRun{
			{ProjectID: "p1", Name: "before", How: "finished", Ended: statusNow.Add(-80 * time.Hour)},
			{ProjectID: "p1", Name: "two-days", How: "finished", Ended: statusNow.Add(-40 * time.Hour)},
			{ProjectID: "p2", Name: "garden-old", How: "finished", Ended: statusNow.Add(-40 * time.Hour)},
			{ProjectID: "p2", Name: "garden-new", How: "finished", Ended: statusNow.Add(-time.Hour)},
		},
		Reports: []WorkerReport{{ProjectID: "p1", Name: "w9", At: statusNow.Add(-30 * time.Hour)}},
		Merged:  []MergedPR{{Repo: "o/web", Number: 4, ProjectID: "p1", MergedAt: statusNow.Add(-26 * time.Hour)}},
	}
	return f
}

func doneTexts(s Status) string {
	var out []string
	for _, d := range s.Done {
		out = append(out, d.Text)
	}
	return strings.Join(out, ",")
}

func TestDoneWithoutALookIsToday(t *testing.T) {
	s := BuildStatus(lookedFacts())
	if !s.Since.IsZero() || doneTexts(s) != "garden-new finished" {
		t.Errorf("since %v done %q", s.Since, doneTexts(s))
	}
}

func TestDoneSinceALookDaysAgoPerProject(t *testing.T) {
	f := lookedFacts()
	f.Looked = map[string]time.Time{"p1": statusNow.Add(-50 * time.Hour), "p2": statusNow.Add(-2 * time.Hour), "gone": statusNow.Add(-500 * time.Hour)}
	s := BuildStatus(f)
	got := doneTexts(s)
	for _, want := range []string{"two-days finished", "w9 DONE", "#4 merged", "garden-new finished"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	for _, not := range []string{"before", "garden-old"} {
		if strings.Contains(got, not) {
			t.Errorf("%q is from before its project's look: %q", not, got)
		}
	}
	if !s.Since.Equal(statusNow.Add(-50 * time.Hour)) {
		t.Errorf("since %v", s.Since)
	}
}

func TestAProjectWithoutALookUsesTheEarliestLook(t *testing.T) {
	f := lookedFacts()
	f.Looked = map[string]time.Time{"p1": statusNow.Add(-50 * time.Hour)}
	if got := doneTexts(BuildStatus(f)); !strings.Contains(got, "garden-old") {
		t.Errorf("the new project counts from today, not the look: %q", got)
	}
	f.Looked = map[string]time.Time{"p1": statusNow.Add(time.Hour)}
	if s := BuildStatus(f); !s.Since.IsZero() {
		t.Errorf("a look in the future was used: %v", s.Since)
	}
}

func TestDoneHasPullRequestResultsSinceTheLook(t *testing.T) {
	f := lookedFacts()
	f.Looked = map[string]time.Time{"p1": statusNow.Add(-50 * time.Hour), "p2": statusNow.Add(-50 * time.Hour)}
	f.Boards = []Board{{Project: Project{ID: "p1", Name: "web"}, Blocks: []BlockItems{{Items: []Item{{
		ID: "x", PR: &PR{Number: 12},
		Flow: &Placement{History: []Evidence{
			{Kind: EvidenceReview, Outcome: OutcomeClean, Known: Reported, At: statusNow.Add(-20 * time.Hour)},
			{Kind: EvidenceTest, Outcome: OutcomeFailed, Known: Reported, At: statusNow.Add(-90 * time.Hour)},
			{Kind: EvidenceReviewHelper, Known: Guessed, At: statusNow.Add(-time.Hour)},
			{Kind: EvidenceChecks, Outcome: OutcomePassed, Known: Seen, Use: CannotPlace, At: statusNow.Add(-time.Hour)},
		}},
	}}}}}}
	s := BuildStatus(f)
	got := doneTexts(s)
	if !strings.Contains(got, "#12 review clean") || strings.Contains(got, "test failed") || strings.Contains(got, "checks") || s.Results != 1 {
		t.Errorf("results %d done %q", s.Results, got)
	}
}
