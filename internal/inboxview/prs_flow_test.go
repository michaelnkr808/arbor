package inboxview

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

type flowGH struct {
	mu     sync.Mutex
	calls  [][]string
	open   map[string]string
	merged map[string]string
	fail   error
}

func (f *flowGH) run(_ context.Context, _, _ string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, args)
	f.mu.Unlock()
	if args[0] == "auth" {
		return nil, nil
	}
	repo, state := args[3], args[5]
	if state == "merged" {
		if f.fail != nil {
			return nil, f.fail
		}
		return []byte(f.merged[repo]), nil
	}
	return []byte(f.open[repo]), nil
}

func (f *flowGH) poller(flow bool) Poller {
	p := (&fakeGH{}).poller()
	p.Run, p.Flow = f.run, flow
	return p
}

const flowHead40 = "c0ffee00c0ffee00c0ffee00c0ffee00c0ffee01"

var flowJSON = strings.NewReplacer("HEAD", flowHead40, "ESC", "\\"+"u001b").Replace(`[
 {"number": 7, "title": "Add the inbox", "url": "https://github.com/o/web/pull/7", "updatedAt": "2023-11-14T20:00:00Z",
  "headRefName": "inbox", "isDraft": false, "headRefOid": "HEAD",
  "commits": [{"oid": "HEAD", "committedDate": "2023-11-14T17:00:00Z", "messageHeadline": "made-up"},
              {"oid": "not-a-commit", "committedDate": "2023-11-14T17:30:00Z"}],
  "comments": [
   {"id": "c1", "author": {"login": "made-up-user"}, "authorAssociation": "OWNER", "body": "Review #7 at HEAD: findingsESC[31m\nsecond line", "createdAt": "2023-11-14T18:00:00Z"},
   {"id": "c2", "author": {"login": "made-up-user"}, "authorAssociation": "OWNER", "body": "` + strings.Repeat("x", 500) + `", "createdAt": "2023-11-14T18:30:00Z"}
  ],
  "reviews": [{"author": {"login": "made-up-user"}, "authorAssociation": "MEMBER", "state": "CHANGES_REQUESTED", "submittedAt": "2023-11-14T19:00:00Z", "commit": {"oid": "HEAD"}}],
  "statusCheckRollup": [{"__typename": "CheckRun", "name": "unitESC[31m", "status": "COMPLETED", "conclusion": "FAILURE"},
                        {"__typename": "StatusContext", "context": "deploy", "state": "PENDING"}]}
]`)

func TestPollAsksForTheFlowOnlyWhenTheFlowIsOn(t *testing.T) {
	plain := &flowGH{open: map[string]string{"o/web": "[]", "o/api": "[]"}}
	res := plain.poller(false).Poll(context.Background(), pollProjects)
	if len(plain.calls) != 3 || res.Flow || res.Merged != nil {
		t.Fatalf("with the page closed: %d calls %q, flow %v", len(plain.calls), plain.calls, res.Flow)
	}
	for _, c := range plain.calls[1:] {
		if c[len(c)-1] != PRFields {
			t.Errorf("a closed-page call asks for %q", c[len(c)-1])
		}
	}
	flow := &flowGH{open: map[string]string{"o/web": "[]", "o/api": "[]"}, merged: map[string]string{"o/web": "[]", "o/api": "[]"}}
	res = flow.poller(true).Poll(context.Background(), pollProjects)
	if !res.Flow || len(flow.calls) != 5 {
		t.Fatalf("with the page open: %d calls %q", len(flow.calls), flow.calls)
	}
	want := []string{
		"auth status --hostname github.com",
		"pr list -R o/web --state open --limit 30 --json " + PRFlowFields,
		"pr list -R o/web --state merged --search " + MergedSearch(t0) + " --limit 11 --json " + PRMergedFields,
		"pr list -R o/api --state open --limit 30 --json " + PRFlowFields,
		"pr list -R o/api --state merged --search " + MergedSearch(t0) + " --limit 11 --json " + PRMergedFields,
	}
	for i, c := range flow.calls {
		if got := strings.Join(c, " "); got != want[i] {
			t.Errorf("call %d: %q, want %q", i, got, want[i])
		}
	}
}

func TestPollReadsTheFlowFields(t *testing.T) {
	f := &flowGH{open: map[string]string{"o/web": flowJSON, "o/api": "[]"}, merged: map[string]string{"o/web": "[]", "o/api": "[]"}}
	res := f.poller(true).Poll(context.Background(), pollProjects)
	var p *pipeline.GHPull
	for _, pr := range res.PRs {
		if pr.Number == 7 {
			p = pr.Pull
		}
	}
	if p == nil {
		t.Fatalf("no flow data for #7: %+v", res.PRs)
	}
	if p.HeadRefOid != flowHead40 || len(p.Commits) != 1 || p.Commits[0].Oid != flowHead40 {
		t.Errorf("head %q commits %+v: a malformed commit id must be dropped", p.HeadRefOid, p.Commits)
	}
	if len(p.Comments) != 2 || strings.Contains(p.Comments[0].Body, "second line") || len(p.Comments[1].Body) > pipeline.StampMaxLine+1 {
		t.Errorf("only the first line, capped, is kept: %q", p.Comments)
	}
	if s, ok := pipeline.ParseStamp(p.Comments[1].Body); ok {
		t.Errorf("a too long first line became a stamp: %+v", s)
	}
	if len(p.Reviews) != 1 || p.Reviews[0].State != "CHANGES_REQUESTED" || p.Reviews[0].Commit.Oid != flowHead40 || p.Reviews[0].AuthorAssociation != "MEMBER" {
		t.Errorf("reviews %+v", p.Reviews)
	}
	if len(p.StatusCheckRollup) != 2 || strings.ContainsRune(p.StatusCheckRollup[0].Name, 0x1b) || p.StatusCheckRollup[1].Context != "deploy" {
		t.Errorf("checks %+v", p.StatusCheckRollup)
	}
}

func TestPollReadsMergedToday(t *testing.T) {
	var many []string
	for i := 1; i <= 11; i++ {
		many = append(many, `{"number": `+strconv.Itoa(100+i)+`, "title": "t", "mergedAt": "2023-11-14T10:00:00Z", "headRefName": "b"}`)
	}
	f := &flowGH{open: map[string]string{"o/web": "[]", "o/api": "[]"}, merged: map[string]string{
		"o/web": `[{"number": 5, "title": "DoneESC[2J", "mergedAt": "2023-11-14T10:00:00Z", "headRefName": "done", "headRefOid": "x"}]`,
		"o/api": "[" + strings.Join(many, ",") + "]",
	}}
	f.merged["o/web"] = strings.ReplaceAll(f.merged["o/web"], "ESC", "\\"+"u001b")
	res := f.poller(true).Poll(context.Background(), pollProjects)
	var web, api []MergedPR
	for _, m := range res.Merged {
		if m.Repo == "o/web" {
			web = append(web, m)
		} else {
			api = append(api, m)
		}
	}
	if len(web) != 1 || web[0].Number != 5 || strings.ContainsRune(web[0].Title, 0x1b) || web[0].HeadRef != "done" || web[0].ProjectID != "a" {
		t.Errorf("merged on o/web %+v", web)
	}
	if len(api) != 10 || !res.MergedFull["o/api"] || res.MergedFull["o/web"] {
		t.Errorf("11 merged on o/api: kept %d, full %v", len(api), res.MergedFull)
	}
}

func TestPollMergedCallFailingLeavesTheOpenList(t *testing.T) {
	f := &flowGH{open: map[string]string{"o/web": flowJSON, "o/api": "[]"}, fail: errors.New("boom")}
	res := f.poller(true).Poll(context.Background(), pollProjects)
	if res.Failed || len(res.PRs) != 1 || !res.MergedUnknown["o/web"] || !res.MergedUnknown["o/api"] {
		t.Errorf("failed %v, prs %d, merged unknown %v", res.Failed, len(res.PRs), res.MergedUnknown)
	}
}

func TestFailedReadKeepsTheFlow(t *testing.T) {
	var s State
	pull := &pipeline.GHPull{Number: 7}
	s.TakePRs(PRResult{At: t0, Flow: true, PRs: []PR{{Repo: "o/web", Number: 7, Pull: pull}}, Merged: []MergedPR{{Repo: "o/web", Number: 5}},
		MergedFull: map[string]bool{"o/web": true}})
	s.TakePRs(PRResult{At: t0.Add(5 * time.Minute), Note: NoteUnreachable, Failed: true})
	if !s.PRs.Flow || len(s.PRs.Merged) != 1 || s.PRs.PRs[0].Pull != pull || !s.PRs.MergedFull["o/web"] {
		t.Errorf("a failed read lost the flow: %+v", s.PRs)
	}
	s.TakePRs(PRResult{At: t0.Add(10 * time.Minute)})
	if s.PRs.Flow || s.PRs.Merged != nil {
		t.Errorf("a good read without the flow kept the old flow: %+v", s.PRs)
	}
}

func TestMergedSearchCoversTheLocalDay(t *testing.T) {
	for _, c := range []struct {
		now  time.Time
		want string
	}{
		{time.Date(2026, 5, 6, 9, 0, 0, 0, time.FixedZone("west", -8*3600)), "merged:>=2026-05-06T08:00:00+00:00"},
		{time.Date(2026, 5, 6, 23, 59, 0, 0, time.FixedZone("west", -8*3600)), "merged:>=2026-05-06T08:00:00+00:00"},
		{time.Date(2026, 5, 6, 0, 30, 0, 0, time.FixedZone("east", 9*3600)), "merged:>=2026-05-05T15:00:00+00:00"},
		{time.Date(2026, 5, 6, 0, 0, 0, 0, time.UTC), "merged:>=2026-05-06T00:00:00+00:00"},
	} {
		if got := MergedSearch(c.now); got != c.want {
			t.Errorf("%v: %q, want %q", c.now, got, c.want)
		}
	}
}

func TestPollMergedTimeoutKeepsTheOpenList(t *testing.T) {
	f := &flowGH{open: map[string]string{"o/web": flowJSON, "o/api": "[]"}, merged: map[string]string{"o/web": "[]", "o/api": "[]"}}
	p := f.poller(true)
	p.CallTimeout = 50 * time.Millisecond
	run := p.Run
	p.Run = func(ctx context.Context, dir, bin string, args ...string) ([]byte, error) {
		if len(args) > 5 && args[5] == "merged" {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return run(ctx, dir, bin, args...)
	}
	res := p.Poll(context.Background(), pollProjects)
	if res.Failed || res.Note != "" || len(res.PRs) != 1 || !res.MergedUnknown["o/web"] || !res.MergedUnknown["o/api"] {
		t.Errorf("a slow merged list failed the read: failed %v, note %q, %d pull requests, merged unknown %v", res.Failed, res.Note, len(res.PRs), res.MergedUnknown)
	}
}

func TestPollPutsAMergeInTheProjectItsFilesAreIn(t *testing.T) {
	f := &flowGH{open: map[string]string{"o/web": "[]", "o/api": "[]"}, merged: map[string]string{"o/web": `[
 {"number": 5, "title": "sub", "mergedAt": "2023-11-14T10:00:00Z", "headRefName": "s", "files": [{"path": "sub/a.go"}, {"path": "sub/b.go"}]},
 {"number": 6, "title": "root", "mergedAt": "2023-11-14T10:00:00Z", "headRefName": "r", "files": [{"path": "README.md"}]}]`, "o/api": "[]"}}
	res := f.poller(true).Poll(context.Background(), pollProjects)
	got := map[int]string{}
	for _, m := range res.Merged {
		got[m.Number] = m.ProjectID
	}
	if got[5] != "a2" || got[6] != "a" {
		t.Errorf("merges by project %v, want #5 in a2 and #6 in a", got)
	}
}

func TestReadTimesAreWallClock(t *testing.T) {
	f := &flowGH{open: map[string]string{"o/web": "[]", "o/api": "[]"}, merged: map[string]string{"o/web": "[]", "o/api": "[]"}}
	for _, flow := range []bool{false, true} {
		p := f.poller(flow)
		p.Now = nil
		if at := p.Poll(context.Background(), pollProjects).At; at.IsZero() || strings.Contains(at.String(), "m=") {
			t.Errorf("the read time %v carries the monotonic clock, which stops while the Mac sleeps", at)
		}
		p.LookPath = func(string) (string, error) { return "", errors.New("no gh") }
		if at := p.Poll(context.Background(), pollProjects).At; strings.Contains(at.String(), "m=") {
			t.Errorf("the no-gh read time %v carries the monotonic clock", at)
		}
	}
}
