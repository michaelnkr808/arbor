package pipeline

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func flowFactsFor(prs ...PR) Facts {
	return Facts{
		Projects: []Project{{ID: "p", Name: "proj", Lead: "boss", Git: GitYes, Repo: "o/r", RepoKnown: true}},
		GH:       GH{Status: GHOK, ReadAt: at(100), GoodAt: at(100)},
		Now:      at(102),
		FlowRead: true,
		PRs:      prs,
	}
}

func openPR(n int, head string, p *GHPull) PR {
	return PR{Repo: "o/r", Number: n, Title: "t", HeadRef: head, ProjectID: "p", Updated: at(50), Pull: p}
}

func blockOf(b Board, n int) []BlockID {
	var out []BlockID
	for _, bl := range b.Blocks {
		for _, it := range bl.Items {
			if it.PR != nil && it.PR.Number == n {
				out = append(out, bl.Block.ID)
			}
		}
	}
	return out
}

func TestBuildFlowPlacesEachItemWhereTheModelSays(t *testing.T) {
	a, b := oid('a'), oid('b')
	fix := pull(11, a, b).stamp(1, "Review", b, "findings")
	both := pull(12, a, b).stamp(1, "Test", a, "findings")
	f := flowFactsFor(openPR(11, "x", fix), openPR(12, "y", both), openPR(13, "z", pull(13, a)))
	bd := BuildFlow(f)[0]
	for n, want := range map[int][]BlockID{11: {InFix}, 12: {InReview, InTest}, 13: {InReview}} {
		if got := blockOf(bd, n); !reflect.DeepEqual(got, want) {
			t.Errorf("#%d in %v, want %v", n, got, want)
		}
	}
	var twice int
	for _, it := range bd.Items() {
		if it.PR.Number == 12 {
			twice++
		}
	}
	if twice != 2 {
		t.Errorf("an item in two boxes is visited %d times, want 2", twice)
	}
	if bd.Flow == nil || bd.Flow.Fold != "" {
		t.Fatalf("flow info %+v", bd.Flow)
	}
}

func TestBuildFlowMergedTodayIsNotSelectable(t *testing.T) {
	f := flowFactsFor()
	f.Merged = []MergedPR{{Repo: "o/r", Number: 5, HeadRef: "done-branch", MergedAt: at(90)}}
	f.Agents = []Agent{{Key: "w", ProjectID: "p", Name: "w", Role: "worker", Branch: "done-branch"}}
	bd := BuildFlow(f)[0]
	if got := blockOf(bd, 5); !reflect.DeepEqual(got, []BlockID{MergedToday}) {
		t.Fatalf("#5 in %v", got)
	}
	for _, it := range bd.Items() {
		if it.Block == MergedToday {
			t.Errorf("merged today is selectable: %+v", it)
		}
	}
	if len(bd.Items()) != 0 {
		t.Errorf("the merged branch still shows as work: %d items", len(bd.Items()))
	}
}

func TestBuildFlowLeadQuestionAndHelpersAreGuesses(t *testing.T) {
	a := oid('a')
	ready := pull(21, a).stamp(1, "Ready", a, "")
	f := flowFactsFor(openPR(21, "r", ready))
	if got := blockOf(BuildFlow(f)[0], 21); reflect.DeepEqual(got, []BlockID{YourWord}) {
		t.Fatal("a ready report alone reached your word")
	}
	f.Questions = []LeadQuestion{{ProjectID: "p", PRs: []int{21}, At: at(2)}}
	bd := BuildFlow(f)[0]
	if got := blockOf(bd, 21); !reflect.DeepEqual(got, []BlockID{YourWord}) {
		t.Fatalf("#21 in %v, want your word", got)
	}
	if it, _ := bd.Find(bd.Items()[0].ID); !it.Flow.Guessed {
		t.Error("your word from the lead's question is not marked a guess")
	}
	tested := pull(22, a).stamp(1, "Test", a, "clean")
	g := flowFactsFor(openPR(23, "h", pull(23, a)), openPR(22, "q", tested))
	g.Helpers = []HelperFact{{ProjectID: "p", Test: true, PRs: []int{23}}}
	if got := blockOf(BuildFlow(g)[0], 23); !reflect.DeepEqual(got, []BlockID{InReview, InTest}) {
		t.Errorf("#23 with a test helper in %v", got)
	}
}

func TestBuildFlowWithoutTheFlowFieldsPlacesByOpenState(t *testing.T) {
	f := flowFactsFor(PR{Repo: "o/r", Number: 1, HeadRef: "d", Draft: true, ProjectID: "p"}, PR{Repo: "o/r", Number: 2, HeadRef: "e", ProjectID: "p"})
	f.FlowRead = false
	bd := BuildFlow(f)[0]
	if !reflect.DeepEqual(blockOf(bd, 1), []BlockID{Working}) || !reflect.DeepEqual(blockOf(bd, 2), []BlockID{InReview}) {
		t.Errorf("draft %v, open %v", blockOf(bd, 1), blockOf(bd, 2))
	}
	if bd.Flow.Read {
		t.Error("the board says its reviews were read")
	}
}

func TestBuildFlowFoldsWhatGitHubFeeds(t *testing.T) {
	for _, c := range []struct {
		gh   GH
		repo string
		want string
	}{
		{GH{Status: GHMissing}, "o/r", FoldMissing},
		{GH{Status: GHNotLogged}, "o/r", FoldNotLogged},
		{GH{Status: GHNotRead}, "o/r", FoldNotRead},
		{GH{Status: GHUnreachable}, "o/r", FoldNoReach},
		{GH{Status: GHOK, GoodAt: at(1)}, "", FoldNoRemote},
	} {
		f := flowFactsFor()
		f.GH, f.Projects[0].Repo = c.gh, c.repo
		f.Agents = []Agent{{Key: "w", ProjectID: "p", Name: "w", Role: "worker", Branch: "x"}}
		bd := BuildFlow(f)[0]
		if bd.Flow.Fold != c.want {
			t.Errorf("%+v: fold %q, want %q", c.gh, bd.Flow.Fold, c.want)
		}
		for _, it := range bd.Items() {
			if it.Block != Working || it.PR != nil {
				t.Errorf("%+v: %s in %s with PR %v", c.gh, it.Name(), it.Block, it.PR != nil)
			}
		}
		for _, n := range bd.Notes {
			if strings.HasPrefix(n, "gh ") {
				t.Errorf("%+v: the header and the fold already say it: %q", c.gh, n)
			}
		}
	}
}

func TestArborStepsBoardsCarryNoFlow(t *testing.T) {
	f := flowFactsFor(openPR(1, "x", pull(1, oid('a'))))
	for _, b := range Build(f) {
		if b.Flow != nil {
			t.Error("Build gave a flow board")
		}
		for _, it := range b.Items() {
			if it.Flow != nil {
				t.Error("Build gave an item a placement")
			}
		}
	}
}

func TestHelperTaskAndNamedPRs(t *testing.T) {
	for task, want := range map[string][2]bool{
		"Review pipeline page PR": {false, true}, "Re-review #12": {false, true}, "Tester run on #44": {true, true},
		"Test: settings": {true, true}, "Build the thing": {false, false}, "": {false, false},
	} {
		test, ok := HelperTask(task)
		if test != want[0] || ok != want[1] {
			t.Errorf("%q: test %v ok %v", task, test, ok)
		}
	}
	got := NamedPRs("see #12, #7 and #12 again; not a#3 nor #04 nor #5x nor ##")
	if !reflect.DeepEqual(got, []int{12, 7}) {
		t.Errorf("NamedPRs %v", got)
	}
	if NamedPRs("#1234567890") != nil {
		t.Error("a ten-digit number was read")
	}
}

func TestFlowItemsKeepTheirAgeFromGitHub(t *testing.T) {
	f := flowFactsFor(openPR(1, "x", pull(1, oid('a'))))
	f.Now = at(102).Add(time.Hour)
	it := BuildFlow(f)[0].Items()[0]
	if !it.LastMove.Equal(at(50)) {
		t.Errorf("last move %v", it.LastMove)
	}
}

func TestMergedTodayIsTheLocalDay(t *testing.T) {
	for _, c := range []struct {
		zone       *time.Location
		now        time.Time
		kept, gone []time.Time
	}{
		{time.FixedZone("west", -8*3600), time.Date(2026, 5, 6, 9, 0, 0, 0, time.FixedZone("west", -8*3600)),
			[]time.Time{time.Date(2026, 5, 6, 8, 5, 0, 0, time.UTC), time.Date(2026, 5, 6, 16, 30, 0, 0, time.UTC)},
			[]time.Time{time.Date(2026, 5, 6, 0, 13, 0, 0, time.UTC), time.Date(2026, 5, 6, 7, 59, 0, 0, time.UTC)}},
		{time.FixedZone("east", 9*3600), time.Date(2026, 5, 6, 0, 30, 0, 0, time.FixedZone("east", 9*3600)),
			[]time.Time{time.Date(2026, 5, 5, 15, 0, 0, 0, time.UTC), time.Date(2026, 5, 5, 15, 20, 0, 0, time.UTC)},
			[]time.Time{time.Date(2026, 5, 5, 14, 59, 0, 0, time.UTC), time.Date(2026, 5, 4, 23, 0, 0, 0, time.UTC)}},
	} {
		f := flowFactsFor()
		f.Now = c.now
		n := 100
		want := map[int]bool{}
		for _, at := range c.kept {
			f.Merged = append(f.Merged, MergedPR{Repo: "o/r", Number: n, MergedAt: at, ProjectID: "p"})
			want[n] = true
			n++
		}
		for _, at := range c.gone {
			f.Merged = append(f.Merged, MergedPR{Repo: "o/r", Number: n, MergedAt: at, ProjectID: "p"})
			n++
		}
		bd := BuildFlow(f)[0]
		got := map[int]bool{}
		for _, bl := range bd.Blocks {
			for _, it := range bl.Items {
				if bl.Block.ID == MergedToday {
					got[it.PR.Number] = true
				}
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: merged today %v, want %v", c.zone, got, want)
		}
	}
}

func TestMergedByRepositoryAloneIsAGuess(t *testing.T) {
	f := flowFactsFor()
	f.Projects = append(f.Projects, Project{ID: "q", Name: "other", Git: GitYes, Repo: "o/r", RepoKnown: true})
	f.Merged = []MergedPR{{Repo: "o/r", Number: 5, HeadRef: "x", MergedAt: at(90)}, {Repo: "o/r", Number: 6, HeadRef: "y", MergedAt: at(90), ProjectID: "q"}}
	bds := BuildFlow(f)
	for _, bd := range bds {
		for _, bl := range bd.Blocks {
			for _, it := range bl.Items {
				switch {
				case it.PR.Number == 5 && (bd.Project.ID != "p" || !it.ByRepo):
					t.Errorf("#5 in %s, by repository %v", bd.Project.ID, it.ByRepo)
				case it.PR.Number == 6 && (bd.Project.ID != "q" || it.ByRepo):
					t.Errorf("#6 in %s, by repository %v", bd.Project.ID, it.ByRepo)
				}
			}
		}
	}
}
