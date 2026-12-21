package pipeline

import (
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)

func at(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }

func oid(c byte) string { return strings.Repeat(string(c), 40) }

func pull(n int, commits ...string) *GHPull {
	p := &GHPull{Number: n}
	for i, c := range commits {
		p.Commits = append(p.Commits, GHCommit{Oid: c, CommittedDate: at(i)})
	}
	p.HeadRefOid = commits[len(commits)-1]
	return p
}

func (p *GHPull) say(m int, body string) *GHPull {
	p.Comments = append(p.Comments, GHComment{"OWNER", body, at(m)})
	return p
}

func (p *GHPull) stamp(m int, kind, commit, outcome string) *GHPull {
	body := fmt.Sprintf("%s #%d at %s", kind, p.Number, commit)
	if outcome != "" {
		body += ": " + outcome
	}
	return p.say(m, body)
}

func (p *GHPull) review(m int, state, commit string) *GHPull {
	p.Reviews = append(p.Reviews, GHReview{AuthorAssociation: "OWNER", State: state, SubmittedAt: at(m), Commit: GHRef{commit}})
	return p
}

func (p *GHPull) checks(conclusions ...string) *GHPull {
	for _, c := range conclusions {
		p.StatusCheckRollup = append(p.StatusCheckRollup, GHCheck{Typename: "CheckRun", Status: "COMPLETED", Conclusion: c})
	}
	return p
}

func okGH() GH { return GH{Status: GHOK, ReadAt: at(100), GoodAt: at(100)} }

func flowOf(gh GH, work ...Work) FlowBoard {
	return PlaceFlow(FlowFacts{GH: gh, Now: at(102), Work: work})
}

func first(work ...Work) Placement { return flowOf(okGH(), work...).Items[0] }

func testedElsewhere() Work {
	p := pull(900, oid('9')).stamp(1, "Test", oid('9'), "clean")
	return Work{Pull: p}
}

func blocks(pl Placement) string {
	var s []string
	for _, b := range pl.Blocks {
		s = append(s, string(b))
	}
	return strings.Join(s, "+")
}

func wantPlace(t *testing.T, name string, pl Placement, want string, reported, guessed bool) {
	t.Helper()
	if got := blocks(pl); got != want || pl.Reported != reported || pl.Guessed != guessed {
		t.Errorf("%s: placed in %q reported %v guessed %v; want %q reported %v guessed %v", name, got, pl.Reported, pl.Guessed, want, reported, guessed)
	}
}

func TestPlacementRulesInOrder(t *testing.T) {
	a, b := oid('a'), oid('b')
	merged := pull(1, a).stamp(5, "Review", a, "findings").checks("FAILURE")
	merged.MergedAt = at(9)
	wantPlace(t, "merged beats a finding", first(Work{Pull: merged}), "merged today", false, false)

	word := pull(2, a).stamp(5, "Review", a, "findings").stamp(6, "Ready", a, "").checks("SUCCESS")
	wantPlace(t, "a later ready with passing checks beats an earlier finding", first(Work{Pull: word}), "your word", true, false)

	fix := pull(3, a).stamp(5, "Review", a, "findings").checks("SUCCESS")
	wantPlace(t, "findings beat checks", first(Work{Pull: fix}), "fix", true, false)

	check := pull(4, a).stamp(5, "Review", a, "clean").checks("FAILURE")
	pl := first(Work{Pull: check})
	wantPlace(t, "reported clean review and checks seen, no tester here", pl, "check", true, false)
	if pl.Checks.Verdict != VerdictFindings || pl.Checks.Reported || !pl.ChecksSeen {
		t.Errorf("failed GitHub checks keep it in check, said as failed: %+v", pl.Checks)
	}

	review := pull(5, a)
	wantPlace(t, "open with nothing on it", first(Work{Pull: review}), "review", false, false)

	draft := pull(6, a)
	draft.IsDraft = true
	wantPlace(t, "draft with nothing on it", first(Work{Pull: draft}), "working", false, false)

	wantPlace(t, "no pull request", first(Work{}), "working", false, false)

	moved := pull(7, a).stamp(5, "Review", a, "clean").checks("FAILURE")
	wantPlace(t, "earlier commit reviewed, a later one pushed", first(Work{Pull: moved, GitHead: b}), "review", false, false)
}

func TestLaterFailureBeatsEarlierReady(t *testing.T) {
	a := oid('a')
	p := pull(10, a).stamp(5, "Ready", a, "").stamp(6, "Test", a, "findings").checks("SUCCESS")
	wantPlace(t, "test findings after ready", first(Work{Pull: p, LeadAsks: true}, testedElsewhere()), "fix", true, false)

	q := pull(11, a).review(5, "APPROVED", a).review(6, "CHANGES_REQUESTED", a)
	wantPlace(t, "changes asked after an approval", first(Work{Pull: q}), "fix", false, false)

	c := pull(12, a).stamp(5, "Ready", a, "").stamp(6, "Checks", a, "failed").checks("SUCCESS")
	if blocks(first(Work{Pull: c, LeadAsks: true})) == "your word" {
		t.Errorf("a reported checks failure after the ready must keep it from your word")
	}

	r := pull(13, a).stamp(5, "Test", a, "findings").stamp(6, "Ready", a, "").checks("SUCCESS")
	wantPlace(t, "ready after the finding, in time order", first(Work{Pull: r}, testedElsewhere()), "your word", true, false)
}

func TestReportAloneNeverMovesToCheckOrYourWord(t *testing.T) {
	a := oid('a')
	alone := pull(20, a).stamp(5, "Review", a, "clean").stamp(6, "Test", a, "clean").stamp(7, "Checks", a, "passed").stamp(8, "Ready", a, "")
	pl := first(Work{Pull: alone}, testedElsewhere())
	wantPlace(t, "every report, nothing seen", pl, "review", true, false)
	if pl.Review.Verdict != VerdictDone || !pl.Review.Reported {
		t.Errorf("its line says reported clean: %+v", pl.Review)
	}

	failing := pull(21, a).stamp(5, "Review", a, "clean").stamp(8, "Ready", a, "").checks("FAILURE", "SKIPPED")
	wantPlace(t, "ready report with checks failing and no other seen signal", first(Work{Pull: failing}), "check", true, false)

	skipped := pull(22, a).stamp(8, "Ready", a, "").checks("SKIPPED")
	if blocks(first(Work{Pull: skipped})) == "your word" {
		t.Errorf("skipped checks are not passed checks")
	}

	asks := pull(23, a).stamp(5, "Review", a, "clean").stamp(8, "Ready", a, "")
	wantPlace(t, "ready report and the lead asks naming it", first(Work{Pull: asks, LeadAsks: true, LeadAsksAt: at(9)}), "your word", true, true)
	asks.checks("FAILURE")
	wantPlace(t, "the same with failing checks", first(Work{Pull: asks, LeadAsks: true, LeadAsksAt: at(9)}), "check", true, false)

	approved := pull(24, a).review(8, "APPROVED", a)
	wantPlace(t, "an approving GitHub review", first(Work{Pull: approved}), "your word", false, false)

	outsider := pull(25, a).review(8, "APPROVED", a)
	outsider.Reviews[0].AuthorAssociation = "NONE"
	wantPlace(t, "an approval from outside the repository", first(Work{Pull: outsider}), "review", false, false)
}

func TestRedOrPendingChecksKeepItOutOfYourWord(t *testing.T) {
	a := oid('a')
	failing := pull(140, a).review(5, "APPROVED", a).checks("FAILURE")
	pl := first(Work{Pull: failing})
	wantPlace(t, "an approval beside failing checks", pl, "check", false, false)
	if pl.Checks.Verdict != VerdictFindings {
		t.Errorf("the strip says the checks failed: %+v", pl.Checks)
	}
	pending := pull(141, a).review(5, "APPROVED", a)
	pending.StatusCheckRollup = []GHCheck{{Typename: "CheckRun", Status: "IN_PROGRESS"}}
	wantPlace(t, "an approval beside checks still running", first(Work{Pull: pending}), "check", false, false)
	asks := pull(142, a).review(5, "APPROVED", a).stamp(6, "Ready", a, "").checks("SUCCESS", "FAILURE")
	wantPlace(t, "approval, ready and the lead asking, one check failed", first(Work{Pull: asks, LeadAsks: true}), "check", false, false)
	passing := pull(143, a).stamp(5, "Review", a, "clean").stamp(6, "Ready", a, "").checks("SUCCESS")
	wantPlace(t, "a ready report and passing checks", first(Work{Pull: passing}), "your word", true, false)
	nochecks := pull(144, a).review(5, "APPROVED", a)
	wantPlace(t, "an approval with no checks on the repository", first(Work{Pull: nochecks}), "your word", false, false)
}

func TestReviewWithNoOutcomeNeverAdvances(t *testing.T) {
	a := oid('a')
	commented := pull(150, a).review(5, "COMMENTED", a).checks("SUCCESS")
	pl := first(Work{Pull: commented})
	wantPlace(t, "a GitHub review that only commented", pl, "review", false, false)
	if pl.Review.Verdict != VerdictNoOutcome || pl.Review.Reported || pl.R != 1 {
		t.Errorf("reviewed, no outcome said: %+v", pl.Review)
	}
	said := pull(151, a).stamp(5, "Review", a, "").checks("SUCCESS")
	pl = first(Work{Pull: said})
	wantPlace(t, "a review stamp with no outcome", pl, "review", true, false)
	if pl.Review.Verdict != VerdictNoOutcome || !pl.Review.Reported {
		t.Errorf("reported, no outcome said: %+v", pl.Review)
	}
	tested := pull(152, a).stamp(5, "Review", a, "clean").stamp(6, "Test", a, "").checks("SUCCESS")
	pl = first(Work{Pull: tested})
	wantPlace(t, "a test stamp with no outcome", pl, "test", true, false)
	if pl.Test.Verdict != VerdictNoOutcome || pl.Untested {
		t.Errorf("tested, no outcome said: %+v", pl)
	}
	later := pull(153, a).review(5, "APPROVED", a).review(6, "COMMENTED", a).checks("FAILURE")
	if pl := first(Work{Pull: later}); pl.Review.Verdict != VerdictDone || blocks(pl) != "check" {
		t.Errorf("a comment after an approval leaves the approval: %+v", pl)
	}
}

func TestReportAgainstSeenFactIsMixed(t *testing.T) {
	a := oid('a')
	p := pull(30, a).review(5, "CHANGES_REQUESTED", a).stamp(6, "Review", a, "clean").checks("SUCCESS")
	pl := first(Work{Pull: p})
	if pl.Review.Verdict != VerdictMixed || !pl.Review.Reported {
		t.Errorf("reported clean after changes asked: %+v", pl.Review)
	}
	wantPlace(t, "mixed review", pl, "review", true, false)

	q := pull(31, a).review(5, "APPROVED", a).stamp(6, "Review", a, "findings")
	pl = first(Work{Pull: q})
	if pl.Review.Verdict != VerdictMixed {
		t.Errorf("reported findings after an approval: %+v", pl.Review)
	}

	c := pull(32, a).stamp(6, "Checks", a, "passed").checks("FAILURE")
	pl = first(Work{Pull: c})
	if pl.Checks.Verdict != VerdictMixed || !pl.Checks.Reported {
		t.Errorf("reported checks pass beside failed checks: %+v", pl.Checks)
	}

	agree := pull(33, a).review(5, "APPROVED", a).stamp(6, "Review", a, "clean")
	pl = first(Work{Pull: agree})
	if pl.Review.Verdict != VerdictDone || pl.Review.Reported {
		t.Errorf("a report that agrees with a seen fact leaves it seen: %+v", pl.Review)
	}
}

func TestRoundsCountDistinctCommitsOnly(t *testing.T) {
	a, b, c, d := oid('a'), oid('b'), oid('c'), oid('d')
	p := pull(40, a, b, c, d).
		stamp(5, "Review", a, "findings").
		stamp(6, "Review", a, "findings").
		stamp(7, "Test", a, "findings").
		stamp(8, "Review", c, "findings").
		stamp(9, "Test", c, "clean").
		stamp(10, "Ready", c, "").
		stamp(11, "Checks", c, "passed")
	pl := first(Work{Pull: p})
	if pl.R != 2 || pl.T != 2 || !pl.RReported || !pl.TReported {
		t.Errorf("two reviewed commits, two tested, pushes b and d not counted: R%d T%d %v %v", pl.R, pl.T, pl.RReported, pl.TReported)
	}
	if pl.Loops != 2 {
		t.Errorf("findings on a and c, each followed by a commit: %d loops", pl.Loops)
	}
	s := pull(41, a, b).review(5, "CHANGES_REQUESTED", a).review(9, "APPROVED", b)
	pl = first(Work{Pull: s})
	if pl.R != 2 || pl.RReported || pl.T != 0 {
		t.Errorf("seen reviews only: R%d %v T%d", pl.R, pl.RReported, pl.T)
	}
	m := pull(42, a, b).review(5, "CHANGES_REQUESTED", a).stamp(9, "Review", b, "clean")
	pl = first(Work{Pull: m})
	if pl.R != 2 || !pl.RReported {
		t.Errorf("one counted commit rests on a report only: R%d %v", pl.R, pl.RReported)
	}
	if pl := first(Work{Pull: pull(44, a, b).stamp(5, "Review", b, "findings")}); pl.Loops != 0 {
		t.Errorf("findings on the head with no commit after them are no loop yet: %d", pl.Loops)
	}
	pushes := pull(43, a, b, c)
	if pl := first(Work{Pull: pushes}); pl.R != 0 || pl.T != 0 || pl.Loops != 0 {
		t.Errorf("pushes alone count nothing: %+v", pl)
	}
}

func TestRebaseDropsRemovedCommits(t *testing.T) {
	gone, kept, head := oid('1'), oid('2'), oid('3')
	p := pull(50, kept, head).
		stamp(5, "Review", gone, "findings").
		stamp(6, "Review", kept, "findings").
		stamp(7, "Test", gone, "clean").
		review(8, "APPROVED", gone)
	pl := first(Work{Pull: p})
	if pl.R != 1 || pl.T != 0 || pl.Loops != 1 {
		t.Errorf("only the kept commit counts: R%d T%d loops %d", pl.R, pl.T, pl.Loops)
	}
	dropped := 0
	for _, e := range pl.History {
		if e.Commit == gone {
			if e.Use != CannotPlace || e.Why != WhyNotInPull || e.OnHead {
				t.Errorf("a removed commit's evidence stays as a report Arbor cannot place: %+v", e)
			}
			dropped++
		}
	}
	if dropped != 3 {
		t.Errorf("the removed commit's three pieces of evidence stay in the history: %d", dropped)
	}
	wantPlace(t, "after the rebase", pl, "review", false, false)
}

func TestReportsLeftOut(t *testing.T) {
	a := oid('a')
	cases := map[string]*GHPull{
		"wrong number":  pull(60, a).say(5, "Review #61 at "+a+": findings"),
		"short commit":  pull(60, a).say(5, "Review #60 at "+a[:8]+": findings"),
		"not in the pr": pull(60, a).say(5, "Review #60 at "+oid('f')+": findings"),
		"not a stamp":   pull(60, a).say(5, "Review of #60 at "+a[:8]+": findings"),
	}
	outside := pull(60, a).stamp(5, "Review", a, "findings")
	outside.Comments[0].AuthorAssociation = "NONE"
	cases["outside author"] = outside
	for name, p := range cases {
		p.checks("FAILURE")
		pl := first(Work{Pull: p})
		wantPlace(t, name, pl, "review", false, false)
		if pl.R != 0 || pl.Loops != 0 || pl.Review.Verdict != VerdictNone {
			t.Errorf("%s: counted: %+v", name, pl)
		}
		n := 0
		for _, e := range pl.History {
			if e.Kind != EvidenceCommit {
				n++
				if e.Use == Placed {
					t.Errorf("%s: placed %+v", name, e)
				}
			}
		}
		if n != 1 {
			t.Errorf("%s: the comment stays in the history once: %d", name, n)
		}
	}
	tests := pull(61, a).stamp(5, "Test", a, "clean")
	tests.Comments[0].AuthorAssociation = "NONE"
	if b := flowOf(okGH(), Work{Pull: tests}); b.Tested || b.TestBox != NoteNoTester {
		t.Errorf("an outside author's test report does not make the project tested")
	}
}

func TestReviewAndTestSideBySide(t *testing.T) {
	a, b := oid('a'), oid('b')
	p := pull(70, a, b).stamp(5, "Review", a, "findings").stamp(6, "Test", a, "clean").checks("FAILURE")
	pl := first(Work{Pull: p})
	wantPlace(t, "tested before, new head", pl, "review+test", false, false)

	q := pull(71, a).stamp(5, "Review", a, "clean").checks("FAILURE")
	wantPlace(t, "a test helper runs on it", first(Work{Pull: q, Helpers: []Helper{{Test: true, Since: at(6)}}}, testedElsewhere()), "test", true, true)

	r := pull(72, a, b).stamp(5, "Test", a, "clean").stamp(6, "Review", b, "clean").checks("FAILURE")
	wantPlace(t, "reviewed, not yet tested on the head", first(Work{Pull: r}), "test", true, false)

	s := pull(73, a).stamp(5, "Test", a, "clean").stamp(6, "Review", a, "clean").checks("FAILURE")
	pl = first(Work{Pull: s})
	wantPlace(t, "reviewed and tested", pl, "check", true, false)
	if pl.Untested {
		t.Errorf("tested on the head is not untested")
	}
	if pl := first(Work{Pull: r}); pl.Untested {
		t.Errorf("tested on an earlier commit is not the never-tested arm")
	}
}

func TestLightProcessReachesCheckUntested(t *testing.T) {
	a := oid('a')
	light := pull(85, a).stamp(5, "Review", a, "clean").checks("FAILURE")
	pl := first(Work{Pull: light}, testedElsewhere())
	wantPlace(t, "reviewed, never tested, no helper", pl, "check", true, false)
	if !pl.Untested || pl.T != 0 || pl.Test.Verdict != VerdictNone {
		t.Errorf("the untested field is set and nothing says clean: %+v", pl)
	}
	helped := first(Work{Pull: light, Helpers: []Helper{{Test: true, Since: at(6)}}}, testedElsewhere())
	wantPlace(t, "the same with a test helper running", helped, "test", true, true)
	if helped.Untested {
		t.Errorf("an item in test is not marked untested")
	}
	b := oid('b')
	earlier := pull(86, a, b).stamp(5, "Test", a, "clean").stamp(6, "Review", b, "clean").checks("FAILURE")
	pl = first(Work{Pull: earlier})
	wantPlace(t, "tested on an earlier commit, not on the head", pl, "test", true, false)
	if pl.Untested {
		t.Errorf("tested before is not never tested")
	}
	ready := pull(87, a).stamp(5, "Review", a, "clean").stamp(6, "Ready", a, "").checks("FAILURE")
	pl = first(Work{Pull: ready}, testedElsewhere())
	wantPlace(t, "a ready report alone, never tested", pl, "check", true, false)
	asked := pull(88, a).stamp(5, "Review", a, "clean").stamp(6, "Ready", a, "")
	pl = first(Work{Pull: asked, LeadAsks: true}, testedElsewhere())
	wantPlace(t, "ready with the lead asking, never tested", pl, "your word", true, true)
	if !pl.Untested {
		t.Errorf("your word keeps the untested mark")
	}
}

func TestNoTesterIsNotObserved(t *testing.T) {
	a := oid('a')
	p := pull(80, a).stamp(5, "Review", a, "clean").checks("FAILURE")
	b := flowOf(okGH(), Work{Pull: p, Helpers: []Helper{{Test: true, Since: at(1)}}})
	if b.Tested || b.TestBox != NoteNoTester {
		t.Errorf("no test seen in the project: %+v", b)
	}
	pl := b.Items[0]
	wantPlace(t, "no tester", pl, "check", true, false)
	if pl.T != 0 || pl.Test.Verdict != VerdictNone {
		t.Errorf("nothing counts as tested: %+v", pl)
	}
	open := flowOf(okGH(), Work{Pull: pull(81, a), Helpers: []Helper{{Test: true, Since: at(1)}}}).Items[0]
	wantPlace(t, "a test helper in a project with no tester", open, "review", false, false)
	b = flowOf(okGH(), Work{Pull: p}, testedElsewhere())
	if !b.Tested || b.TestBox != "" {
		t.Errorf("a test report in the project: %+v", b)
	}
	pl = b.Items[0]
	wantPlace(t, "the project tests, this one was never tested", pl, "check", true, false)
	if !pl.Untested || pl.T != 0 || pl.Test.Verdict != VerdictNone {
		t.Errorf("never tested stays said as untested, never as clean: %+v", pl)
	}
}

func TestGitHubMissingLoggedOutOrNotRead(t *testing.T) {
	a := oid('a')
	p := pull(90, a).stamp(5, "Review", a, "findings").review(6, "APPROVED", a)
	cases := []struct {
		gh     GH
		header string
	}{
		{GH{Status: GHMissing}, "gh not installed"},
		{GH{Status: GHNotLogged}, "gh not logged in (gh auth login)"},
		{GH{Status: GHNotRead}, "not read yet"},
		{GH{Status: GHUnreachable}, "not read yet"},
	}
	for _, c := range cases {
		b := flowOf(c.gh, Work{Pull: p, NeedsYou: true}, Work{})
		if b.GitHubKnown || b.Header != c.header || b.Stale {
			t.Errorf("%v: known %v header %q", c.gh.Status, b.GitHubKnown, b.Header)
		}
		for i, pl := range b.Items {
			if !pl.PRUnknown || pl.R != 0 || len(pl.History) != 0 {
				t.Errorf("%v item %d: nothing from GitHub is known: %+v", c.gh.Status, i, pl)
			}
		}
		if got := b.Items[0]; blocks(got) != "needs you" || len(got.From) != 1 || got.From[0] != Working {
			t.Errorf("%v: the needs-you path still comes from Arbor's records: %+v", c.gh.Status, got)
		}
		if blocks(b.Items[1]) != "working" {
			t.Errorf("%v: working still shows", c.gh.Status)
		}
	}
	if b := flowOf(okGH(), Work{}); b.Items[0].PRUnknown {
		t.Errorf("with GitHub read, no pull request is known to be none")
	}
}

func TestStaleRead(t *testing.T) {
	a, b := oid('a'), oid('b')
	p := pull(100, a).stamp(5, "Review", a, "clean").stamp(6, "Test", a, "clean").checks("FAILURE")
	fresh := PlaceFlow(FlowFacts{GH: GH{Status: GHUnreachable, GoodAt: at(90), ReadAt: at(100)}, Now: at(100), Work: []Work{{Pull: p}}})
	if fresh.Header != "GitHub read 10m ago" || fresh.Stale || !fresh.GitHubKnown || !fresh.Items[0].FromOldRead {
		t.Errorf("ten minutes old: %+v", fresh)
	}
	edge := PlaceFlow(FlowFacts{GH: GH{Status: GHUnreachable, GoodAt: at(85)}, Now: at(100), Work: []Work{{Pull: p}}})
	if edge.Stale {
		t.Errorf("exactly fifteen minutes is not yet older than fifteen")
	}
	old := PlaceFlow(FlowFacts{GH: GH{Status: GHUnreachable, GoodAt: at(60)}, Now: at(100), Work: []Work{{Pull: p}}})
	if old.Header != "GitHub 40m old" || !old.Stale || blocks(old.Items[0]) != "check" {
		t.Errorf("forty minutes old: %q stale %v in %q", old.Header, old.Stale, blocks(old.Items[0]))
	}
	moved := PlaceFlow(FlowFacts{GH: GH{Status: GHUnreachable, GoodAt: at(60)}, Now: at(100), Work: []Work{{Pull: p, GitHead: b}}})
	pl := moved.Items[0]
	if !pl.HeadMoved || blocks(pl) != "review+test" || pl.ChecksSeen || pl.Review.Verdict != VerdictNone {
		t.Errorf("the head moved since GitHub was last read: %+v", pl)
	}
	behind := PlaceFlow(FlowFacts{GH: okGH(), Now: at(101), Work: []Work{{Pull: pull(101, a, b), GitHead: a}}})
	if behind.Items[0].HeadMoved {
		t.Errorf("a worktree behind the pull request's head did not move it")
	}
	if h := flowOf(GH{Status: GHOK, GoodAt: at(102)}).Header; h != "GitHub read just now" {
		t.Errorf("header %q", h)
	}
}

func TestCappedCounts(t *testing.T) {
	var commits []string
	for i := 0; i < PullCap; i++ {
		commits = append(commits, fmt.Sprintf("%040x", i+1))
	}
	if !first(Work{Pull: pull(110, commits...)}).Capped {
		t.Errorf("a pull request at the most gh gives has incomplete counts")
	}
	p := pull(111, oid('a'))
	for i := 0; i < PullCap; i++ {
		p.say(i, "hi")
	}
	if !first(Work{Pull: p}).Capped {
		t.Errorf("comments at the cap")
	}
	if first(Work{Pull: pull(112, commits[:PullCap-1]...)}).Capped {
		t.Errorf("under the cap")
	}
}

func TestNeedsYouSaysWhereItCameFrom(t *testing.T) {
	a, b := oid('a'), oid('b')
	p := pull(120, a, b).stamp(5, "Review", a, "findings").stamp(6, "Test", a, "clean")
	pl := first(Work{Pull: p, NeedsYou: true})
	if blocks(pl) != "needs you" || len(pl.From) != 2 || pl.From[0] != InReview || pl.From[1] != InTest {
		t.Errorf("needs you from review and test: %+v", pl)
	}
}

func readAnswer(t *testing.T) []GHPull {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "gh_open_made_up.json"))
	if err != nil {
		t.Fatal(err)
	}
	var pulls []GHPull
	if err := json.Unmarshal(raw, &pulls); err != nil {
		t.Fatal(err)
	}
	if len(pulls) == 0 {
		t.Fatal("no pull requests in the answer")
	}
	return pulls
}

func TestAnswerShapedLikeThisProject(t *testing.T) {
	pulls := readAnswer(t)
	var work []Work
	for i := range pulls {
		work = append(work, Work{Pull: &pulls[i]})
	}
	b := flowOf(okGH(), work...)
	if b.Tested || b.TestBox != NoteNoTester {
		t.Errorf("plain comments carry no test report Arbor can read")
	}
	comments := 0
	for i, pl := range b.Items {
		p := pulls[i]
		want := "review"
		if p.IsDraft {
			want = "working"
		}
		wantPlace(t, "#"+strconv.Itoa(p.Number), pl, want, false, false)
		if pl.R != 0 || pl.T != 0 || pl.Loops != 0 || pl.Review.Verdict != VerdictNone {
			t.Errorf("#%d: nothing counted from plain comments: %+v", p.Number, pl)
		}
		if !pl.ChecksSeen || pl.Checks.Reported {
			t.Errorf("#%d: GitHub's own checks are seen", p.Number)
		}
		for _, e := range pl.History {
			if e.Kind == EvidenceUnreadable {
				comments++
				if e.Use != Unreadable || e.Commit != "" {
					t.Errorf("#%d: %+v", p.Number, e)
				}
			}
		}
		if len(p.Reviews) != 0 {
			t.Errorf("#%d: the answer has no GitHub reviews", p.Number)
		}
	}
	if comments == 0 {
		t.Errorf("the answer's comments are listed as not readable")
	}
}

func TestAnswerWithStampedComments(t *testing.T) {
	var p GHPull
	for _, q := range readAnswer(t) {
		if q.Number == 34 {
			p = q
		}
	}
	if len(p.Commits) != 3 || len(p.Comments) != 3 {
		t.Fatalf("#34 changed shape: %d commits %d comments", len(p.Commits), len(p.Comments))
	}
	first, head := p.Commits[0].Oid, p.HeadRefOid
	p.Comments[0].Body = "Review #34 at " + first + ": findings\n" + p.Comments[0].Body
	p.Comments[1].Body = "Review #34 at " + head + ": clean\n" + p.Comments[1].Body
	p.Comments[2].Body = "Test #34 at " + head + ": clean\n" + p.Comments[2].Body
	b := flowOf(okGH(), Work{Pull: &p})
	pl := b.Items[0]
	wantPlace(t, "#34 stamped", pl, "check", true, false)
	if pl.R != 2 || pl.T != 1 || !pl.RReported || !pl.TReported || pl.Loops != 1 || !b.Tested {
		t.Errorf("#34 stamped: R%d T%d loops %d", pl.R, pl.T, pl.Loops)
	}
	if pl.Checks.Verdict != VerdictNone || !pl.ChecksSeen {
		t.Errorf("skipped GitHub checks are seen, neither passed nor failed: %+v", pl.Checks)
	}
}

func TestNoCommentTextLeavesTheModel(t *testing.T) {
	a := oid('a')
	evil := []string{
		"EVIL\u202e",
		"Review #130 at " + a + ": findings EVIL",
		"Review #130 at " + a + ": clean\nEVIL\x1b]0;x\x07",
		strings.Repeat("EVIL", 1<<14),
		"\x00EVIL\r\n",
	}
	p := pull(130, a)
	for i, e := range evil {
		p.say(i, e)
	}
	p.Comments[0].AuthorAssociation = "NONE"
	b := flowOf(okGH(), Work{Pull: p, LeadAsks: true, Helpers: []Helper{{Since: at(1)}}})
	allowed := map[string]bool{"": true, a: true, NoteNoTester: true, b.Header: true}
	for _, id := range []BlockID{Working, NeedsYou, InReview, InFix, InTest, InCheck, YourWord, MergedToday} {
		allowed[string(id)] = true
	}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.String:
			if !allowed[v.String()] || strings.Contains(v.String(), "EVIL") {
				t.Errorf("text left the model: %.40q", v.String())
			}
		case reflect.Struct:
			if v.Type() == reflect.TypeOf(time.Time{}) {
				return
			}
			for i := 0; i < v.NumField(); i++ {
				walk(v.Field(i))
			}
		case reflect.Slice:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		case reflect.Ptr, reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Map:
			t.Errorf("a map in the model's output")
		default:
		}
	}
	walk(reflect.ValueOf(b))
	if len(b.Items[0].History) != 1+len(evil)+2 {
		t.Errorf("history: %d", len(b.Items[0].History))
	}
}

func TestPackageMakesNoIO(t *testing.T) {
	allowed := map[string]bool{"sort": true, "strconv": true, "strings": true, "time": true, "unicode": true, "unicode/utf8": true}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		checked++
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if !allowed[path] {
				t.Errorf("%s imports %s: the package makes no I/O", name, path)
			}
		}
		if strings.Contains(string(src), "time.Now(") || strings.Contains(string(src), "time.Since(") {
			t.Errorf("%s reads the clock: the time comes in the facts", name)
		}
	}
	if checked < 3 {
		t.Errorf("checked %d files", checked)
	}
}
