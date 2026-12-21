package inboxview

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The Pipeline page reads two more fields from the same pr list call: the
// branch a pull request asks to merge and whether it is a draft. The call
// count and the calls themselves stay what they were; only the --json list
// grows by exactly those two names.
func TestPollAddsOnlyTheHeadBranchAndDraftFields(t *testing.T) {
	before := "number,title,url,updatedAt,comments,files" // the field list before the Pipeline page
	if PRFields != before+",headRefName,isDraft" {
		t.Fatalf("PRFields = %q, want the old list plus headRefName and isDraft", PRFields)
	}
	webWithBranches := strings.ReplaceAll(`[
 {"number": 7, "title": "Add the inbox", "url": "https://github.com/o/web/pull/7", "updatedAt": "2023-11-14T20:00:00Z",
  "comments": [], "headRefName": "arbor/inbox", "isDraft": true},
 {"number": 9, "title": "Ready one", "url": "https://github.com/o/web/pull/9", "updatedAt": "2023-11-14T21:00:00Z",
  "comments": [], "headRefName": "fixESC[31m-it", "isDraft": false}
]`, "ESC", "\\"+"u001b")
	f := &fakeGH{lists: map[string]string{"o/web": webWithBranches, "o/api": "[]"}}
	res := f.poller().Poll(context.Background(), pollProjects)
	if len(f.calls) != 3 {
		t.Fatalf("%d gh calls, want auth status and one pr list per repository: %q", len(f.calls), f.calls)
	}
	for _, c := range f.calls[1:] {
		if strings.Join(c[2:4], " ") != "pr list" {
			t.Errorf("a call that is not pr list: %q", c)
		}
	}
	byNumber := map[int]PR{}
	for _, p := range res.PRs {
		byNumber[p.Number] = p
	}
	if p := byNumber[7]; p.HeadRef != "arbor/inbox" || !p.Draft {
		t.Errorf("PR 7: head %q draft %v", p.HeadRef, p.Draft)
	}
	if p := byNumber[9]; p.Draft || strings.ContainsRune(p.HeadRef, 0x1b) || !strings.HasPrefix(p.HeadRef, "fix") {
		t.Errorf("PR 9: head %q draft %v (the branch name must be cleaned)", p.HeadRef, p.Draft)
	}
	want := map[string]string{"a": "o/web", "a2": "O/Web", "b": "o/api"}
	if len(res.Repos) != len(want) {
		t.Errorf("repos %v, want %v", res.Repos, want)
	}
	for id, repo := range want {
		if res.Repos[id] != repo {
			t.Errorf("project %s: repo %q, want %q", id, res.Repos[id], repo)
		}
	}
}

// A repository whose list failed, or came back full, is named as one where a
// branch may have a pull request the read did not list; a failed read keeps
// the last good read's names.
func TestPollNamesTheRepositoriesItIsNotSureOf(t *testing.T) {
	var full []string
	for i := range maxPRs {
		full = append(full, `{"number": `+strconv.Itoa(i+1)+`, "title": "t", "url": "https://github.com/o/web/pull/`+strconv.Itoa(i+1)+`", "updatedAt": "2023-11-14T20:00:00Z", "comments": []}`)
	}
	f := &fakeGH{lists: map[string]string{"o/web": "[" + strings.Join(full, ",") + "]"}, fail: map[string]error{"o/api": errors.New("boom")}}
	res := f.poller().Poll(context.Background(), pollProjects)
	if !res.Unsure["o/web"] || !res.Full["o/web"] || !res.Unsure["o/api"] || res.Full["o/api"] || len(res.Unsure) != 2 {
		t.Errorf("unsure %v, full %v", res.Unsure, res.Full)
	}
	f = &fakeGH{lists: map[string]string{"o/web": "[]", "o/api": "[]"}}
	if res := f.poller().Poll(context.Background(), pollProjects); len(res.Unsure) != 0 || len(res.Full) != 0 {
		t.Errorf("a good read is unsure of %v (full %v)", res.Unsure, res.Full)
	}
	var s State
	s.TakePRs(PRResult{At: t0, Unsure: map[string]bool{"o/web": true}, Full: map[string]bool{"o/web": true}})
	s.TakePRs(PRResult{At: t0.Add(time.Minute), Note: NoteUnreachable, Failed: true})
	if !s.PRs.Unsure["o/web"] || !s.PRs.Full["o/web"] {
		t.Errorf("a failed read lost the names: %v %v", s.PRs.Unsure, s.PRs.Full)
	}
}

// A read that could not reach GitHub keeps the last good read's repositories
// with its pull requests, and PRGoodAt says when that read was.
func TestFailedReadKeepsTheRepositories(t *testing.T) {
	var s State
	s.TakePRs(PRResult{At: t0, PRs: []PR{{Repo: "o/web", Number: 7}}, Repos: map[string]string{"a": "o/web"}})
	s.TakePRs(PRResult{At: t0.Add(5 * time.Minute), Note: NoteUnreachable, Failed: true})
	if s.PRs.Repos["a"] != "o/web" || len(s.PRs.PRs) != 1 {
		t.Errorf("repos %v, PRs %v", s.PRs.Repos, s.PRs.PRs)
	}
	if !s.PRGoodAt().Equal(t0) {
		t.Errorf("good read at %v, want %v", s.PRGoodAt(), t0)
	}
}
