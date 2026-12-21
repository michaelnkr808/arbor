package inboxview

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeGH stands in for gh: it records every call and answers from a table.
// No test here runs the real gh.
type fakeGH struct {
	mu    sync.Mutex
	calls [][]string
	auth  error
	lists map[string]string // repo -> the JSON gh would print
	fail  map[string]error
	block bool // every call waits for its context to end
}

func (f *fakeGH) run(ctx context.Context, dir, bin string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string{bin, dir}, args...))
	f.mu.Unlock()
	if f.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if args[0] == "auth" {
		return nil, f.auth
	}
	repo := args[3] // pr list -R <repo>
	if err := f.fail[repo]; err != nil {
		return nil, err
	}
	return []byte(f.lists[repo]), nil
}

func (f *fakeGH) poller() Poller {
	return Poller{
		LookPath: func(string) (string, error) { return "/fake/gh", nil },
		Run:      f.run,
		RepoOf: func(_ context.Context, dir string) string {
			return map[string]string{"/p/a": "o/web", "/p/a-sub": "O/Web", "/p/b": "o/api"}[dir] // GitHub ignores case: read once
		},
		FolderIn: func(_ context.Context, dir string) (string, bool) {
			return map[string]string{"/p/a": ".", "/p/a-sub": "sub", "/p/b": "."}[dir], dir != "/p/c"
		},
		Now: func() time.Time { return t0 },
	}
}

var pollProjects = []Project{
	{ID: "a", Name: "web", Dir: "/p/a"},
	{ID: "a2", Name: "web-sub", Dir: "/p/a-sub"}, // the same repository: read once
	{ID: "b", Name: "api", Dir: "/p/b"},
	{ID: "c", Name: "notes", Dir: "/p/c"}, // no GitHub remote
	{ID: "personal", Name: "Personal"},    // no folder
}

// webJSON is what gh would print for o/web; ESC stands for a JSON-escaped
// terminal escape in a title.
var webJSON = strings.ReplaceAll(`[
 {"number": 7, "title": "Add the inbox", "url": "https://github.com/o/web/pull/7", "updatedAt": "2023-11-14T20:00:00Z",
  "comments": [
   {"id": "c1", "body": "first look", "createdAt": "2023-11-14T18:00:00Z"},
   {"id": "c2", "body": "\n## Arbor review: 2 findings\nmore", "createdAt": "2023-11-14T19:00:00Z"}
  ]},
 {"number": 8, "title": "SneakyESC[31m title", "url": "https://evil.example/o/web/pull/8", "updatedAt": "2023-11-14T21:00:00Z", "comments": []}
]`, "ESC", "\\"+"u001b")

func TestPollReadsEveryRepositoryOnceWithTheExactArguments(t *testing.T) {
	f := &fakeGH{lists: map[string]string{"o/web": webJSON, "o/api": "[]"}}
	res := f.poller().Poll(context.Background(), pollProjects)
	if res.Note != "" {
		t.Errorf("note %q", res.Note)
	}
	want := []string{
		"/fake/gh  auth status --hostname github.com", // no project folder is gh's cwd
		"/fake/gh  pr list -R o/web --state open --limit 30 --json number,title,url,updatedAt,comments,files,headRefName,isDraft",
		"/fake/gh  pr list -R o/api --state open --limit 30 --json number,title,url,updatedAt,comments,files,headRefName,isDraft",
	}
	var got []string
	for _, c := range f.calls {
		got = append(got, strings.Join(c, " "))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(res.PRs) != 2 {
		t.Fatalf("PRs: %+v", res.PRs)
	}
	newest, seven := res.PRs[0], res.PRs[1]
	if newest.Number != 8 || seven.Number != 7 {
		t.Errorf("not newest first: %d then %d", newest.Number, seven.Number)
	}
	if seven.Comment != "## Arbor review: 2 findings" || seven.CommentID != "c2" || seven.URL != "https://github.com/o/web/pull/7" || seven.Project != "web" || seven.ProjectID != "a" {
		t.Errorf("PR 7: %+v", seven)
	}
	if newest.URL != "" {
		t.Errorf("an address that is not the repository's pull request page was kept: %q", newest.URL)
	}
	if strings.ContainsRune(newest.Title, 0x1b) {
		t.Errorf("the title was not cleaned: %q", newest.Title)
	}
	items := res.Items()
	if items[1].Key != "pr:o/web#7:c2" || items[0].Key != "pr:o/web#8:-" {
		t.Errorf("dismiss keys: %q %q", items[1].Key, items[0].Key)
	}
}

// gh missing: no call at all, and one line that says why.
func TestPollWithoutGHSaysSoAndRunsNothing(t *testing.T) {
	f := &fakeGH{}
	p := f.poller()
	p.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	res := p.Poll(context.Background(), pollProjects)
	if res.Note != NoteNoGH || len(res.PRs) != 0 || len(f.calls) != 0 {
		t.Errorf("note %q, %d PRs, calls %q", res.Note, len(res.PRs), f.calls)
	}
}

// Only gh's own "not logged in" says so; offline or a GitHub error says gh
// could not reach GitHub, and the inbox keeps the last good read.
func TestPollTellsNotLoggedInFromUnreachable(t *testing.T) {
	for _, why := range []string{"error connecting to api.github.com", "HTTP 502: Bad Gateway", "Timeout trying to log in to github.com account someone"} {
		f := &fakeGH{auth: errors.New(why)}
		res := f.poller().Poll(context.Background(), pollProjects)
		if res.Note != NoteUnreachable || !res.Failed {
			t.Errorf("%q: note %q failed %v", why, res.Note, res.Failed)
		}
	}
	var s State
	s.TakePRs(PRResult{At: t0, PRs: []PR{{Repo: "o/web", Number: 7}}})
	s.TakePRs(PRResult{At: t0.Add(5 * time.Minute), Note: NoteUnreachable, Failed: true})
	if len(s.PRs.PRs) != 1 {
		t.Error("a failed read dropped what the last good read found")
	}
	notes := s.groupNotes(KindPR, 1, t0.Add(10*time.Minute))
	if len(notes) != 1 || notes[0] != NoteUnreachable+"; last good read 10m ago" {
		t.Errorf("notes %q", notes)
	}
}

// GitHub's own spelling of the repository (another case, a rename) is kept
// from gh's address; the address must still be a github.com pull request
// page with the right number.
func TestParsePRsFollowsGitHubsSpelling(t *testing.T) {
	out := `[
	 {"number": 1, "title": "caps", "url": "https://github.com/Example-Owner/Example-Repo/pull/1"},
	 {"number": 2, "title": "renamed", "url": "https://github.com/example-owner/example-new/pull/2"},
	 {"number": 3, "title": "wrong number", "url": "https://github.com/example-owner/example-repo/pull/4"},
	 {"number": 5, "title": "other host", "url": "https://github.com.evil.example/example-owner/example-repo/pull/5"},
	 {"number": 6, "title": "extra", "url": "https://github.com/example-owner/example-repo/pull/6?x=1"}
	]`
	prs, _, err := parsePRs([]byte(out), "example-owner/example-repo")
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ repo, url string }{
		{"Example-Owner/Example-Repo", "https://github.com/Example-Owner/Example-Repo/pull/1"},
		{"example-owner/example-new", "https://github.com/example-owner/example-new/pull/2"},
		{"example-owner/example-repo", ""}, {"example-owner/example-repo", ""}, {"example-owner/example-repo", ""},
	}
	for i, w := range want {
		if prs[i].Repo != w.repo || prs[i].URL != w.url {
			t.Errorf("PR %d: repo %q url %q, want %q %q", prs[i].Number, prs[i].Repo, prs[i].URL, w.repo, w.url)
		}
	}
	if !PRURLOK("https://github.com/Example-Owner/Example-Repo/pull/1", "example-owner/example-repo", 1) ||
		PRURLOK("https://github.com/example-owner/example-repo/pull/1", "example-owner/example-repo", 2) ||
		PRURLOK("https://github.com/someone/else/pull/1", "example-owner/example-repo", 1) {
		t.Error("PRURLOK")
	}
}

// Two projects in sub-folders of one repository and one at its top: a pull
// request belongs to the deepest project that holds every file it changes.
func TestPollPicksTheProjectFromTheChangedFiles(t *testing.T) {
	list := `[
	 {"number": 1, "title": "only web", "url": "https://github.com/o/mono/pull/1", "updatedAt": "2023-11-14T20:00:00Z", "files": [{"path": "web/a.go"}, {"path": "web/deep/b.go"}]},
	 {"number": 2, "title": "only api", "url": "https://github.com/o/mono/pull/2", "updatedAt": "2023-11-14T20:01:00Z", "files": [{"path": "api/a.go"}]},
	 {"number": 3, "title": "both", "url": "https://github.com/o/mono/pull/3", "updatedAt": "2023-11-14T20:02:00Z", "files": [{"path": "web/a.go"}, {"path": "api/a.go"}]},
	 {"number": 4, "title": "neither", "url": "https://github.com/o/mono/pull/4", "updatedAt": "2023-11-14T20:03:00Z", "files": [{"path": "README.md"}]},
	 {"number": 5, "title": "no files", "url": "https://github.com/o/mono/pull/5", "updatedAt": "2023-11-14T20:04:00Z"},
	 {"number": 6, "title": "web-lookalike", "url": "https://github.com/o/mono/pull/6", "updatedAt": "2023-11-14T20:05:00Z", "files": [{"path": "web-extra/a.go"}]}
	]`
	folders := map[string]string{"/m/web": "web", "/m/api": "api/", "/m/top": "."}
	poll := func(projects []Project) map[int]string {
		f := &fakeGH{lists: map[string]string{"o/mono": list}}
		p := f.poller()
		p.RepoOf = func(context.Context, string) string { return "o/mono" }
		p.FolderIn = func(_ context.Context, dir string) (string, bool) { rel, ok := folders[dir]; return rel, ok }
		got := map[int]string{}
		for _, pr := range p.Poll(context.Background(), projects).PRs {
			got[pr.Number] = pr.Project + "/" + pr.ProjectID
		}
		return got
	}
	all := []Project{{ID: "w", Name: "web", Dir: "/m/web"}, {ID: "a", Name: "api", Dir: "/m/api"}, {ID: "t", Name: "top", Dir: "/m/top"}}
	got := poll(all)
	want := map[int]string{1: "web/w", 2: "api/a", 3: "top/t", 4: "top/t", 5: "top/t", 6: "top/t"}
	for n, w := range want {
		if got[n] != w {
			t.Errorf("with a top project, PR %d: %q, want %q", n, got[n], w)
		}
	}
	got = poll(all[:2]) // no project at the top: the repository's short name, no project id
	want = map[int]string{1: "web/w", 2: "api/a", 3: "mono/", 4: "mono/", 5: "mono/", 6: "mono/"}
	for n, w := range want {
		if got[n] != w {
			t.Errorf("without a top project, PR %d: %q, want %q", n, got[n], w)
		}
	}
}

// A project whose folder is inside another project's folder: the deepest
// project that holds every file wins; files in both go to the outer one.
func TestPollNestedProjects(t *testing.T) {
	list := `[
	 {"number": 1, "title": "inner only", "url": "https://github.com/o/mono/pull/1", "files": [{"path": "app/web/a.go"}, {"path": "app/web/b/c.go"}]},
	 {"number": 2, "title": "outer only", "url": "https://github.com/o/mono/pull/2", "files": [{"path": "app/main.go"}]},
	 {"number": 3, "title": "both", "url": "https://github.com/o/mono/pull/3", "files": [{"path": "app/web/a.go"}, {"path": "app/main.go"}]},
	 {"number": 4, "title": "top", "url": "https://github.com/o/mono/pull/4", "files": [{"path": "docs/x.md"}, {"path": "app/web/a.go"}]}
	]`
	folders := map[string]string{"/m/inner": "app/web", "/m/outer": "app", "/m/top": "."}
	f := &fakeGH{lists: map[string]string{"o/mono": list}}
	p := f.poller()
	p.RepoOf = func(context.Context, string) string { return "o/mono" }
	p.FolderIn = func(_ context.Context, dir string) (string, bool) { rel, ok := folders[dir]; return rel, ok }
	// the top project is listed first and the inner one before the outer: order must not matter
	projects := []Project{{ID: "t", Name: "top", Dir: "/m/top"}, {ID: "i", Name: "inner", Dir: "/m/inner"}, {ID: "o", Name: "outer", Dir: "/m/outer"}}
	got := map[int]string{}
	for _, pr := range p.Poll(context.Background(), projects).PRs {
		got[pr.Number] = pr.Project
	}
	want := map[int]string{1: "inner", 2: "outer", 3: "outer", 4: "top"}
	for n, w := range want {
		if got[n] != w {
			t.Errorf("PR %d: %q, want %q", n, got[n], w)
		}
	}
}

// A repository with one project is labelled with that project, whatever the
// files say.
func TestPollOneProjectRepositoryIsUnchanged(t *testing.T) {
	f := &fakeGH{lists: map[string]string{"o/web": `[{"number": 1, "title": "t", "url": "https://github.com/o/web/pull/1", "files": [{"path": "x/y.go"}]}]`}}
	p := f.poller()
	p.FolderIn = func(context.Context, string) (string, bool) { return "elsewhere", true }
	res := p.Poll(context.Background(), []Project{{ID: "a", Name: "web", Dir: "/p/a"}})
	if len(res.PRs) != 1 || res.PRs[0].Project != "web" || res.PRs[0].ProjectID != "a" {
		t.Errorf("%+v", res.PRs)
	}
}

// A pull request with as many files as gh lists may have more: it is not
// judged by them.
func TestProjectOfIgnoresACutFileList(t *testing.T) {
	places := []place{{"w", "web", "web"}, {"t", "mono", "."}}
	files := make([]string, maxGHFiles)
	for i := range files {
		files[i] = "web/f" + strings.Repeat("x", i%3)
	}
	if id, _ := projectOf(places, files, "o/mono"); id != "t" {
		t.Errorf("a full list picked %q", id)
	}
	if id, _ := projectOf(places, files[:3], "o/mono"); id != "w" {
		t.Errorf("a short list picked %q", id)
	}
}

func TestPollNotLoggedInSaysSo(t *testing.T) {
	f := &fakeGH{auth: errors.New("You are not logged into any GitHub hosts. To log in, run: gh auth login")}
	res := f.poller().Poll(context.Background(), pollProjects)
	if res.Note != NoteNotLogged || len(f.calls) != 1 {
		t.Errorf("note %q, calls %q", res.Note, f.calls)
	}
}

// A gh that never answers is given up on at the timeout, and says so.
func TestPollGivesUpAtItsTimeout(t *testing.T) {
	f := &fakeGH{block: true}
	p := f.poller()
	p.Timeout, p.CallTimeout = 100*time.Millisecond, time.Minute
	start := time.Now()
	res := p.Poll(context.Background(), pollProjects)
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the read took %v", took)
	}
	if res.Note != NoteUnreachable {
		t.Errorf("note %q, want %q", res.Note, NoteUnreachable)
	}
	p.Timeout, p.CallTimeout = time.Minute, 50*time.Millisecond // one call's own limit
	if res := p.Poll(context.Background(), pollProjects); res.Note != NoteUnreachable {
		t.Errorf("one call's timeout: note %q", res.Note)
	}
}

// One repository that can't be listed does not hide the others.
func TestPollNamesARepositoryThatFailed(t *testing.T) {
	f := &fakeGH{lists: map[string]string{"o/web": webJSON}, fail: map[string]error{"o/api": errors.New("HTTP 404: Not Found")}}
	res := f.poller().Poll(context.Background(), pollProjects)
	if len(res.PRs) != 2 || !strings.Contains(res.Note, "o/api") || !strings.Contains(res.Note, "404") {
		t.Errorf("note %q, %d PRs", res.Note, len(res.PRs))
	}
}

// RunHardened runs no shell, passes every argument as it is, and keeps the AI
// keys, GIT_* and GH_REPO / GH_HOST away from the program. The program is a
// fake script, never gh.
func TestRunHardenedCleansTheEnvironmentAndUsesNoShell(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-gh")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf 'arg=%s\\n' \"$a\"; done\nenv\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_REPO", "evil/repo")
	t.Setenv("GH_HOST", "evil.example")
	t.Setenv("GIT_DIR", "/elsewhere")
	t.Setenv("ANTHROPIC_API_KEY", "sentinel")
	t.Setenv("GH_TOKEN", "kept")
	out, err := RunHardened(context.Background(), dir, bin, "pr", "$(touch pwned)", "a b")
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{"arg=pr\n", "arg=$(touch pwned)\n", "arg=a b\n", "GH_PROMPT_DISABLED=1", "NO_COLOR=1", "GH_TOKEN=kept"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	for _, bad := range []string{"GH_REPO=", "GH_HOST=", "GIT_DIR=", "ANTHROPIC_API_KEY="} {
		if strings.Contains(text, bad) {
			t.Errorf("%s reached the program", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
		t.Error("an argument ran as a command")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	slow := filepath.Join(dir, "slow")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nsleep 5\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := RunHardened(ctx, dir, slow); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("a slow program: %v", err)
	}
}
