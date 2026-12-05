package inboxview

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/ui"
)

var t0 = time.Unix(1_700_000_000, 0)

// The groups come in their order (needs you, pull requests, flags), each
// newest first, whatever order the reads gave them in; what was dismissed is
// left out, and an agent that needs you can't be.
func TestItemsAreGroupedInOrderAndNewestFirst(t *testing.T) {
	var s State
	s.TakeFlags([]Item{
		{Kind: KindFlag, ID: "flag:p:1", Key: "flag:p:1:failed:a", Title: "old flag", When: t0.Add(-3 * time.Hour)},
		{Kind: KindFlag, ID: "flag:p:2", Key: "flag:p:2:blocked:b", Title: "new flag", When: t0.Add(-time.Minute)},
		{Kind: KindFlag, ID: "flag:p:3", Key: "flag:p:3:failed:c", Title: "dismissed flag", When: t0},
	}, "")
	s.TakePRs(PRResult{At: t0, PRs: []PR{
		{Repo: "o/r", Number: 1, Title: "older pr", Updated: t0.Add(-2 * time.Hour)},
		{Repo: "o/r", Number: 2, Title: "newer pr", Updated: t0.Add(-time.Hour)},
		{Repo: "o/r", Number: 3, Title: "old but commented", Updated: t0.Add(-5 * time.Hour), CommentID: "c9", CommentAt: t0.Add(-10 * time.Minute)},
	}})
	s.Dismiss("flag:p:3:failed:c")
	s.Dismiss("") // never a needs-you item
	needs := []Item{
		{Kind: KindNeeds, ID: "agent:a", RowKey: "a", Title: "first", When: t0.Add(-time.Hour)},
		{Kind: KindNeeds, ID: "agent:b", RowKey: "b", Title: "second", When: t0},
		{Kind: KindNeeds, ID: "agent:c", RowKey: "c", Title: "unstamped"},
	}
	var got []string
	for _, it := range s.Items(needs) {
		got = append(got, it.Title)
	}
	want := []string{"second", "first", "unstamped", "r #3 old but commented", "r #2 newer pr", "r #1 older pr", "new flag", "old flag"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("items:\n %q\nwant\n %q", got, want)
	}
}

// The rows: a heading per group with its count, in order, the items under
// it, a note under an empty group or a pull request read that failed, and the
// selected item marked.
func TestRowsHaveTheThreeHeadingsAndTheirNotes(t *testing.T) {
	var s State
	s.TakePRs(PRResult{Note: NoteNoGH, At: t0})
	items := s.Items([]Item{{Kind: KindNeeds, ID: "agent:a", Title: "asker", Line: "may I?", When: t0.Add(-5 * time.Minute)}})
	rows := s.Rows(items, t0, 80)
	var lines []string
	for _, r := range rows {
		lines = append(lines, r.Name)
	}
	want := []string{"needs you · 1", "asker · may I?", "", "pull requests · 0", NoteNoGH, "", "flags · 0", "nothing waiting"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Fatalf("rows:\n %q\nwant\n %q", lines, want)
	}
	if rows[0].Kind != ui.OneNeedsHead || rows[3].Kind != ui.OneProject || rows[4].Kind != ui.OneNote {
		t.Errorf("kinds: %v %v %v", rows[0].Kind, rows[3].Kind, rows[4].Kind)
	}
	if !rows[1].Selected || rows[1].Catch != "" || rows[1].CatchAge != "5m" {
		t.Errorf("the item row: %+v", rows[1])
	}
}

// A pull request row is the same with or without a comment: the project and
// the number, then the title; the dim line is the comment (when there is one)
// and the age, with no project on it.
func TestPullRequestRowsLeadWithTheProjectAndNumber(t *testing.T) {
	var s State
	s.TakePRs(PRResult{At: t0, PRs: []PR{
		{Repo: "o/mono", Number: 95, Title: "Step 2 audio check", Project: "web", ProjectID: "w", Updated: t0.Add(-50 * time.Minute),
			Comment: "Lead: review done", CommentID: "c1", CommentAt: t0.Add(-10 * time.Minute)},
		{Repo: "o/mono", Number: 7, Title: "No comment here", Project: "api", Updated: t0.Add(-2 * time.Hour)},
		{Repo: "o/mono", Number: 3, Title: "No project", Updated: t0.Add(-3 * time.Hour)},
	}})
	rows := s.Rows(s.Items(nil), t0, 60)
	var got []string
	for _, r := range rows[3:] {
		if r.Kind == ui.OneAgent {
			got = append(got, r.Name+" | "+r.Catch+" | "+r.CatchAge)
		}
	}
	want := []string{
		"web #95 · Step 2 audio check | Lead: review done | 10m",
		"api #7 · No comment here | 2h | ",
		"mono #3 · No project | 3h | ",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("rows:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// At a narrow width the main line (short name, then the text) keeps its
// room and is cut only at its end; the project and the short form go on the
// dim line, the project shortened first (a flag here; a pull request's dim
// line is its comment only).
func TestRowsGiveTheTextTheRoom(t *testing.T) {
	var s State
	s.TakePRs(PRResult{At: t0}) // read: no note under the heading
	items := []Item{
		{Kind: KindFlag, ID: "flag:p:1", Short: "check 1", Detail: "fix", Line: "## Arbor review: 2 findings", Project: "a-long-project-name", When: t0.Add(-time.Hour)},
		{Kind: KindFlag, ID: "flag:p:2", Short: "check 2", Detail: "no line", Project: "web"},
	}
	flag := func(rows []ui.OneRow, n string) ui.OneRow {
		for _, r := range rows {
			if strings.HasPrefix(r.Name, n) {
				return r
			}
		}
		return ui.OneRow{}
	}
	rows := s.Rows(items, t0, 28)
	if got := flag(rows, "check 1").Name; got != "check 1 · ## Arbor r…" {
		t.Errorf("main line %q", got)
	}
	if got := flag(rows, "check 1").Catch; got != "fix · a-long-pro…" {
		t.Errorf("dim line %q", got)
	}
	if r := flag(rows, "check 2"); r.Name+" | "+r.Catch != "check 2 · no line | web" {
		t.Errorf("no line: %q | %q", r.Name, r.Catch)
	}
	wide := s.Rows(items, t0, 80)
	if r := flag(wide, "check 1"); r.Name != "check 1 · ## Arbor review: 2 findings" || r.Catch != "fix · a-long-project-name" {
		t.Errorf("wide: %q | %q", r.Name, r.Catch)
	}
}

// The cursor stays on its item when the list changes, moves within the ends,
// and falls back to the first item when its own is gone.
func TestCursorFollowsItsItem(t *testing.T) {
	var s State
	items := []Item{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	s.Move(items, 1)
	if it, _ := s.Selected(items); it.ID != "b" {
		t.Fatalf("after one down: %q", it.ID)
	}
	s.Move(items, 10)
	if it, _ := s.Selected(items); it.ID != "c" {
		t.Errorf("past the end: %q", it.ID)
	}
	if it, _ := s.Selected([]Item{{ID: "z"}, {ID: "c"}}); it.ID != "c" {
		t.Errorf("the item moved in the list but the cursor did not follow: %q", it.ID)
	}
	if it, _ := s.Selected([]Item{{ID: "x"}, {ID: "y"}}); it.ID != "x" {
		t.Errorf("its item is gone: %q, want the first", it.ID)
	}
	if _, ok := s.Selected(nil); ok {
		t.Error("an empty inbox has a selection")
	}
}

// The pull request read is rate limited: at most every five minutes in the
// background, after a minute when the inbox opens, and never two at once.
func TestPRReadIsRateLimited(t *testing.T) {
	var s State
	if !s.PRDue(t0, false) {
		t.Fatal("the first read is not due")
	}
	s.StartPR(t0)
	if s.PRDue(t0.Add(10*time.Minute), true) {
		t.Error("a second read is due while the first runs")
	}
	s.TakePRs(PRResult{At: t0.Add(time.Second)})
	for _, c := range []struct {
		after   time.Duration
		opening bool
		due     bool
	}{
		{30 * time.Second, true, false},
		{61 * time.Second, true, true},
		{61 * time.Second, false, false},
		{4*time.Minute + 59*time.Second, false, false},
		{5 * time.Minute, false, true},
	} {
		if got := s.PRDue(t0.Add(c.after), c.opening); got != c.due {
			t.Errorf("%v after (opening %v): due %v, want %v", c.after, c.opening, got, c.due)
		}
	}
}

// Who needs you is stamped when first seen, kept while they still do, and
// forgotten when they stop.
func TestSeeNeedsStampsAndForgets(t *testing.T) {
	var s State
	s.SeeNeeds([]string{"a"}, t0)
	s.SeeNeeds([]string{"a", "b"}, t0.Add(time.Minute))
	if !s.NeedsSince("a").Equal(t0) || !s.NeedsSince("b").Equal(t0.Add(time.Minute)) {
		t.Errorf("stamps: a %v b %v", s.NeedsSince("a"), s.NeedsSince("b"))
	}
	s.SeeNeeds([]string{"b"}, t0.Add(2*time.Minute))
	if !s.NeedsSince("a").IsZero() {
		t.Error("an agent that stopped needing you was kept")
	}
}

func TestAgeAndLines(t *testing.T) {
	for d, want := range map[time.Duration]string{10 * time.Second: "now", 5 * time.Minute: "5m", 3 * time.Hour: "3h", 72 * time.Hour: "3d"} {
		if got := Age(t0, t0.Add(-d)); got != want {
			t.Errorf("Age(%v) = %q, want %q", d, got, want)
		}
	}
	if Age(t0, time.Time{}) != "" {
		t.Error("a zero time has an age")
	}
	if got := LastLine("I looked.\n\nShall I go on?\n  \n", 80); got != "Shall I go on?" {
		t.Errorf("LastLine = %q", got)
	}
	if got := FirstLine("\n## Review\nall good", 80); got != "## Review" {
		t.Errorf("FirstLine = %q", got)
	}
	if got := FirstLine("bad \x1b[31mred\x1b[0m", 80); strings.Contains(got, "\x1b") {
		t.Errorf("FirstLine kept an escape: %q", got)
	}
}

// A pull request row at a narrow width: the main line keeps PROJECT #N at its
// start and is cut only at its end, the dim line keeps its age, and nothing is
// wider than the room the rows give it.
func TestPullRequestRowsAtANarrowWidth(t *testing.T) {
	var s State
	s.TakePRs(PRResult{At: t0, PRs: []PR{
		{Repo: "o/mono", Number: 95, Title: "Step 2 audio check, built and ready", Project: "web", Updated: t0.Add(-50 * time.Minute),
			Comment: "Lead: review done, two findings to fix", CommentID: "c1", CommentAt: t0.Add(-10 * time.Minute)},
		{Repo: "o/mono", Number: 7, Title: "A title that is far too long for the row", Project: "api", Updated: t0.Add(-2 * time.Hour)},
	}})
	const width = 28
	rows := s.Rows(s.Items(nil), t0, width)
	var prs []ui.OneRow
	for _, r := range rows {
		if r.Kind == ui.OneAgent {
			prs = append(prs, r)
		}
	}
	if len(prs) != 2 {
		t.Fatalf("%d pull request rows", len(prs))
	}
	mainRoom := width - 1 - 6 // the letter column is one wide
	for i, c := range []struct{ name, catch, age string }{
		{"web #95 · Step 2 aud…", "Lead: review done, two findings to fix", "10m"},
		{"api #7 · A title tha…", "2h", ""},
	} {
		r := prs[i]
		if r.Name != c.name {
			t.Errorf("row %d main line %q, want %q", i, r.Name, c.name)
		}
		if !strings.HasSuffix(r.Name, "…") || !strings.HasPrefix(r.Name, []string{"web #95", "api #7"}[i]) {
			t.Errorf("row %d main line %q is not cut only at its end", i, r.Name)
		}
		if w := ansi.StringWidth(r.Name); w > mainRoom {
			t.Errorf("row %d main line is %d wide, room %d", i, w, mainRoom)
		}
		if r.CatchAge+r.Catch == "" || (i == 0 && r.CatchAge != "10m") || (i == 1 && r.Catch != "2h") {
			t.Errorf("row %d lost its age: %q | %q", i, r.Catch, r.CatchAge)
		}
		if w := ansi.StringWidth(r.Catch) + ageWidth(r.CatchAge); w > width-4-1-1 {
			t.Errorf("row %d dim line is %d wide, room %d", i, w, width-6)
		}
	}
}
