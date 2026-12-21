package pipeline

import (
	"strings"
	"testing"
	"time"
)

func TestALookOlderThanTheCapCountsOnlyTheLastDays(t *testing.T) {
	f := lookedFacts()
	look := statusNow.Add(-20 * 24 * time.Hour)
	f.Looked = map[string]time.Time{"p1": look, "p2": look}
	f.Oldest = OldestCounted(statusNow)
	f.Finished = []FinishedRun{
		{ProjectID: "p1", Name: "sixteen-days", How: "finished", Ended: statusNow.Add(-16 * 24 * time.Hour)},
		{ProjectID: "p2", Name: "five-days", How: "finished", Ended: statusNow.Add(-5 * 24 * time.Hour)},
	}
	f.Reports, f.Merged = nil, nil
	s := BuildStatus(f)
	if got := doneTexts(s); got != "five-days finished" {
		t.Errorf("done %q, want only what ended inside the last %d days", got, LookedDays)
	}
	if !s.Capped || !s.Since.Equal(look) {
		t.Errorf("capped %v since %v", s.Capped, s.Since)
	}
	f.Looked = map[string]time.Time{"p1": statusNow.Add(-2 * 24 * time.Hour)}
	if BuildStatus(f).Capped {
		t.Error("a look two days ago is capped")
	}
}

func TestStatusSaysMoreMergedWhenTheListWasFull(t *testing.T) {
	f := lookedFacts()
	f.Projects[0].Repo = "o/Web"
	f.Looked = map[string]time.Time{"p1": statusNow.Add(-50 * time.Hour)}
	if BuildStatus(f).MergedMore {
		t.Fatal("more merged without a full list")
	}
	f.MergedFull = map[string]bool{"o/web": true}
	if !BuildStatus(f).MergedMore {
		t.Error("a full merged list is not said")
	}
}

func TestAReviewWorkersDoneAndItsResultShowOnce(t *testing.T) {
	f := lookedFacts()
	f.Looked = map[string]time.Time{"p1": statusNow.Add(-50 * time.Hour), "p2": statusNow.Add(-50 * time.Hour)}
	f.Finished, f.Merged = nil, nil
	at := statusNow.Add(-time.Hour)
	f.Boards = []Board{{Project: Project{ID: "p1", Name: "web"}, Blocks: []BlockItems{{Items: []Item{{
		ID: "x", Branch: "fix-x", PR: &PR{Number: 12, HeadRef: "fix-x"},
		Flow: &Placement{History: []Evidence{{Kind: EvidenceReview, Outcome: OutcomeClean, Known: Reported, At: at}}},
	}}}}}}
	f.Reports = []WorkerReport{
		{ProjectID: "p1", Name: "rev12", Task: "review #12", At: at.Add(2 * time.Minute)},
		{ProjectID: "p1", Name: "fixer", Branch: "fix-x", At: at.Add(-5 * time.Minute)},
		{ProjectID: "p1", Name: "rev120", Task: "review #120", At: at.Add(time.Minute)},
		{ProjectID: "p1", Name: "late", Task: "review #12", At: at.Add(-3 * time.Hour)},
	}
	s := BuildStatus(f)
	got := doneTexts(s)
	if strings.Contains(got, "rev12 DONE") || strings.Contains(got, "fixer DONE") {
		t.Errorf("a worker's DONE shows beside its own pull request result: %q", got)
	}
	for _, want := range []string{"#12 review clean", "rev120 DONE", "late DONE"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	if s.Reports != 2 || s.Results != 1 {
		t.Errorf("reports %d results %d", s.Reports, s.Results)
	}
}

func TestTheDiagramSaysMoreMergedTodayOnlyWhenTodaysMergesFillTheList(t *testing.T) {
	f := flowFactsFor()
	today := f.Now.Add(-time.Minute)
	f.MergedFull = map[string]bool{"o/r": true}
	f.Merged = []MergedPR{{Repo: "o/r", Number: 1, ProjectID: "p", MergedAt: today}, {Repo: "o/r", Number: 2, ProjectID: "p", MergedAt: today}}
	if !BuildFlow(f)[0].Flow.MergedMore {
		t.Fatal("a full list of today's merges has no more mark")
	}
	f.Merged = append(f.Merged, MergedPR{Repo: "o/r", Number: 3, ProjectID: "p", MergedAt: f.Now.Add(-72 * time.Hour)})
	if BuildFlow(f)[0].Flow.MergedMore {
		t.Error("older merges turned on the more merged today mark")
	}
}
