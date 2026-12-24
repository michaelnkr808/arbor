package inboxview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/pipeline"
)

// This file reads the open pull requests of every project's GitHub
// repository, with the gh program, in the background (the app runs Poll in a
// command, never on the UI thread).
//
// The idea in plain words: a pull request waits on the owner (Arbor's reviews
// land on it as comments), so the inbox lists the open ones with the first
// line of the newest comment. gh is called the hardened way internal/review
// and internal/gitwork call it: no shell, the argument list as given, a clean
// environment (no AI keys, no GIT_*, no GH_REPO or GH_HOST, no prompts), a
// timeout on every call and on the whole read, capped output, and every word
// it prints cleaned before it is shown. When gh is missing or not logged in
// the group is quietly empty with one line saying why.

// Project is what a read needs of a project: its id, name and folder.
type Project struct {
	ID, Name, Dir string
}

// PR is one open pull request.
type PR struct {
	Repo      string // owner/name
	Number    int
	Title     string
	URL       string // as gh gave it, checked to be a github.com address ("" otherwise)
	Updated   time.Time
	Comment   string // the first line of the newest comment, cleaned ("" for none)
	CommentID string // the newest comment's id ("" for none)
	CommentAt time.Time
	ProjectID string // the project the pull request's files belong to ("" when none does)
	Project   string // that project's name, or the repository's short name when none does
	// HeadRef is the branch the pull request asks to merge (cleaned; it
	// names a branch of the repository or of a fork: gh does not say which).
	HeadRef string
	// Draft is true while the pull request is a draft.
	Draft bool
	Pull  *pipeline.GHPull
}

// key is the dismiss key: the pull request and its newest comment, so a new
// comment brings it back.
func (p PR) key() string {
	c := p.CommentID
	if c == "" {
		c = "-"
	}
	return "pr:" + p.Repo + "#" + strconv.Itoa(p.Number) + ":" + c
}

// PRResult is one read: the pull requests, newest first, and Note, one line
// saying why some or all could not be read ("" when all went well). At is when
// the read ended (zero before the first).
type PRResult struct {
	PRs  []PR
	Note string
	At   time.Time
	// Failed is true when the whole read failed for a reason that is not the
	// owner's setup (NoteUnreachable): the last good read's pull requests
	// stay.
	Failed bool
	// Repos is the GitHub repository (owner/name) of each project whose
	// folder's origin is one, by project id. It is worked out in the same
	// read from the local git config (no gh call), and it is nil when the
	// read ended before it got that far (gh missing, not logged in).
	Repos map[string]string
	// Unsure names (owner/name, lower case) each repository whose list
	// failed or came back full (maxPRs: there may be more), so a branch with
	// no pull request listed there may still have one. Full names the ones
	// that came back full.
	Unsure, Full map[string]bool

	Flow          bool
	Merged        []MergedPR
	MergedFull    map[string]bool
	MergedUnknown map[string]bool
}

type MergedPR struct {
	Repo      string
	Number    int
	Title     string
	HeadRef   string
	ProjectID string
	MergedAt  time.Time
}

// Items are the pull requests as inbox items.
func (r PRResult) Items() []Item {
	out := make([]Item, 0, len(r.PRs))
	for _, p := range r.PRs {
		when := p.Updated
		if p.CommentAt.After(when) {
			when = p.CommentAt
		}
		project := p.Project
		if project == "" {
			project = repoShortName(p.Repo)
		}
		short := project + " #" + strconv.Itoa(p.Number)
		// The main line is Short and Detail (the title); the dim line is Line
		// (the newest comment) and the age. The project is not repeated there.
		out = append(out, Item{
			Kind: KindPR, ID: "pr:" + p.Repo + "#" + strconv.Itoa(p.Number), Key: p.key(),
			ProjectID: p.ProjectID, Project: project,
			Title: short + " " + p.Title,
			Short: short, Detail: p.Title,
			Line: stampWords(p.Comment), When: when, URL: p.URL, Repo: p.Repo, Number: p.Number,
		})
	}
	return out
}

var stampKindWords = map[pipeline.StampKind]string{
	pipeline.StampReview: "reviewed", pipeline.StampTest: "tested", pipeline.StampChecks: "checks", pipeline.StampReady: "ready",
}

var stampOutcomeWords = map[pipeline.Outcome]string{
	pipeline.OutcomeClean: ": clean", pipeline.OutcomeFindings: ": findings", pipeline.OutcomePassed: ": passed", pipeline.OutcomeFailed: ": failed",
}

func stampWords(line string) string {
	st, ok := pipeline.ParseStamp(line)
	if !ok {
		return line
	}
	return stampKindWords[st.Kind] + " #" + strconv.Itoa(st.Number) + stampOutcomeWords[st.Outcome]
}

// repoShortName is the part of owner/name after the slash.
func repoShortName(repo string) string {
	if _, name, ok := strings.Cut(repo, "/"); ok && name != "" {
		return name
	}
	return repo
}

// The notes a read can end with.
const (
	NoteNoGH      = "gh is not installed"
	NoteNotLogged = "gh is not logged in (gh auth login)"
	// NoteUnreachable is every other failure of the whole read: offline, a
	// timeout, an error from GitHub. The inbox adds when the last good read
	// was, and keeps showing what that read found.
	NoteUnreachable = "gh could not reach GitHub"
	noteCouldNotBe  = "gh could not list "
)

// Run runs one program with arguments in a folder and returns what it wrote
// on stdout; a failure carries the first line it wrote on stderr. Tests give
// Poller a fake.
type Run func(ctx context.Context, dir, bin string, args ...string) ([]byte, error)

// Poller reads the pull requests. The zero value is the real thing; tests set
// the functions.
type Poller struct {
	// LookPath finds gh (nil: exec.LookPath).
	LookPath func(string) (string, error)
	// Run runs gh (nil: RunHardened).
	Run Run
	// RepoOf is the GitHub repository (owner/name) the folder's origin remote
	// names, "" for none (nil: read with git through internal/gitwork).
	RepoOf func(ctx context.Context, dir string) string
	// FolderIn is the folder's place inside its repository, relative to the
	// repository's top with slashes ("." for the top itself); ok is false when
	// it can't be told (nil: read with git through internal/gitwork).
	FolderIn func(ctx context.Context, dir string) (rel string, ok bool)
	// Timeout bounds the whole read and CallTimeout each gh call (0: the
	// defaults below).
	Timeout, CallTimeout time.Duration
	// Now is the clock (nil: time.Now).
	Now func() time.Time

	Flow bool

	MergedSince time.Time
}

// The default limits of a read.
const (
	defaultPollTimeout = 90 * time.Second
	defaultCallTimeout = 30 * time.Second
	// maxPRs is how many open pull requests are listed per repository.
	maxPRs = 30
	// maxGHOutput caps what one gh call may print (the comments of thirty pull
	// requests fit easily).
	maxGHOutput = 8 << 20
)

func (p Poller) now() time.Time {
	if p.Now != nil {
		return p.Now().Round(0)
	}
	return time.Now().Round(0)
}

// Poll reads the open pull requests of every project whose folder is a git
// repository with a github.com origin. A repository two projects share is
// read once.
func (p Poller) Poll(ctx context.Context, projects []Project) PRResult {
	total := p.Timeout
	if total <= 0 {
		total = defaultPollTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, total)
	defer cancel()
	look := p.LookPath
	if look == nil {
		look = exec.LookPath
	}
	gh, err := look("gh")
	if err != nil || gh == "" {
		return PRResult{Note: NoteNoGH, At: p.now()}
	}
	run := p.Run
	if run == nil {
		run = RunHardened
	}
	call := func(args ...string) ([]byte, error) {
		each := p.CallTimeout
		if each <= 0 {
			each = defaultCallTimeout
		}
		cctx, ccancel := context.WithTimeout(ctx, each)
		defer ccancel()
		out, err := run(cctx, "", gh, args...) // every call names the repository: no folder of a project is gh's cwd
		if err != nil && cctx.Err() != nil {
			return nil, errTooLong
		}
		return out, err
	}
	repoOf := p.RepoOf
	if repoOf == nil {
		repoOf = originRepo
	}
	folderIn := p.FolderIn
	if folderIn == nil {
		folderIn = folderInRepo
	}
	type repo struct {
		name     string
		projects []Project // every project that pushes to it, in the order given
	}
	var repos []*repo
	byName := map[string]*repo{}
	projectRepos := map[string]string{}
	for _, pr := range projects {
		if pr.Dir == "" || ctx.Err() != nil {
			continue
		}
		name := repoOf(ctx, pr.Dir)
		if name == "" {
			continue
		}
		projectRepos[pr.ID] = name
		r := byName[strings.ToLower(name)] // GitHub's names ignore case
		if r == nil {
			r = &repo{name: name}
			byName[strings.ToLower(name)] = r
			repos = append(repos, r)
		}
		r.projects = append(r.projects, pr)
	}
	unreachable := PRResult{Note: NoteUnreachable, Failed: true, At: p.now()}
	if ctx.Err() != nil {
		return unreachable
	}
	if len(repos) == 0 {
		return PRResult{At: p.now(), Repos: projectRepos}
	}
	if _, err := call("auth", "status", "--hostname", "github.com"); err != nil {
		if !errors.Is(err, errTooLong) && notLoggedIn(err.Error()) {
			return PRResult{Note: NoteNotLogged, At: p.now()}
		}
		return unreachable
	}
	var res PRResult
	var failed []string
	unsure, full := map[string]bool{}, map[string]bool{}
	fields := PRFields
	if p.Flow {
		fields = PRFlowFields
		res.Flow, res.MergedFull, res.MergedUnknown = true, map[string]bool{}, map[string]bool{}
	}
	for _, r := range repos {
		out, err := call("pr", "list", "-R", r.name, "--state", "open", "--limit", strconv.Itoa(maxPRs),
			"--json", fields)
		if errors.Is(err, errTooLong) {
			return unreachable
		}
		if err != nil {
			failed = append(failed, r.name+" ("+common.CleanLine(err.Error(), 80)+")")
			unsure[strings.ToLower(r.name)] = true
			continue
		}
		prs, files, err := parsePRs(out, r.name)
		if err != nil {
			failed = append(failed, r.name+" (its answer could not be read)")
			unsure[strings.ToLower(r.name)] = true
			continue
		}
		if len(prs) >= maxPRs {
			unsure[strings.ToLower(r.name)], full[strings.ToLower(r.name)] = true, true
		}
		if p.Flow {
			pulls := parseFlowPulls(out)
			for i := range prs {
				prs[i].Pull = pulls[prs[i].Number]
			}
		}
		var places []place
		if len(r.projects) > 1 {
			for _, pr := range r.projects {
				if rel, ok := folderIn(ctx, pr.Dir); ok {
					places = append(places, place{id: pr.ID, name: pr.Name, rel: rel})
				}
			}
		}
		for i := range prs {
			if len(r.projects) == 1 {
				prs[i].ProjectID, prs[i].Project = r.projects[0].ID, r.projects[0].Name
			} else {
				prs[i].ProjectID, prs[i].Project = projectOf(places, files[i], r.name)
			}
		}
		res.PRs = append(res.PRs, prs...)
		if p.Flow {
			merged, mfiles, err := p.mergedToday(call, r.name)
			if err != nil {
				res.MergedUnknown[strings.ToLower(r.name)] = true
				continue
			}
			if len(merged) >= maxMerged {
				res.MergedFull[strings.ToLower(r.name)] = true
				merged, mfiles = merged[:maxMerged-1], mfiles[:maxMerged-1]
			}
			for i := range merged {
				if len(r.projects) == 1 {
					merged[i].ProjectID = r.projects[0].ID
				} else {
					merged[i].ProjectID, _ = projectOf(places, mfiles[i], r.name)
				}
			}
			res.Merged = append(res.Merged, merged...)
		}
	}
	if res.Note == "" && len(failed) > 0 {
		res.Note = common.CleanLine(noteCouldNotBe+strings.Join(failed, ", "), 200)
	}
	sort.SliceStable(res.PRs, func(i, j int) bool { return res.PRs[i].Updated.After(res.PRs[j].Updated) })
	res.At = p.now()
	res.Repos = projectRepos
	res.Unsure, res.Full = unsure, full
	return res
}

// notLoggedIn reports whether gh's own words say no account is logged in (or
// its token is no longer good), as gh auth status prints them. Anything else
// (no network, GitHub down) is not the owner's login.
func notLoggedIn(text string) bool {
	t := strings.ToLower(text)
	for _, s := range []string{"not logged in", "is invalid", "no oauth token"} {
		if strings.Contains(t, s) {
			return true
		}
	}
	return false
}

// PRFields are the fields the one pr list call asks gh for, per pull request.
// The Pipeline page reads headRefName and isDraft from the same answer.
const PRFields = "number,title,url,updatedAt,comments,files,headRefName,isDraft"

const (
	PRFlowFields   = PRFields + ",headRefOid,commits,reviews,statusCheckRollup"
	PRMergedFields = "number,title,mergedAt,headRefName,headRefOid,files"
	maxMerged      = 11
)

func MergedSearch(now time.Time) string {
	return MergedSearchSince(now, time.Time{})
}

func MergedSearchSince(now, since time.Time) string {
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if !since.IsZero() && since.Before(from) {
		from = since
	}
	return "merged:>=" + from.UTC().Format("2006-01-02T15:04:05") + "+00:00"
}

func (p Poller) mergedToday(call func(args ...string) ([]byte, error), repo string) ([]MergedPR, [][]string, error) {
	out, err := call("pr", "list", "-R", repo, "--state", "merged", "--search", MergedSearchSince(p.now(), p.MergedSince),
		"--limit", strconv.Itoa(maxMerged), "--json", PRMergedFields)
	if err != nil {
		return nil, nil, err
	}
	var list []struct {
		Number      int       `json:"number"`
		Title       string    `json:"title"`
		MergedAt    time.Time `json:"mergedAt"`
		HeadRefName string    `json:"headRefName"`
		Files       []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, nil, err
	}
	var merged []MergedPR
	var files [][]string
	for _, g := range list {
		if g.Number <= 0 || g.MergedAt.IsZero() {
			continue
		}
		merged = append(merged, MergedPR{Repo: repo, Number: g.Number, Title: common.CleanLine(g.Title, 200),
			HeadRef: common.CleanLine(g.HeadRefName, 200), MergedAt: g.MergedAt})
		var fs []string
		for _, f := range g.Files {
			fs = append(fs, f.Path)
		}
		files = append(files, fs)
	}
	return merged, files, nil
}

type flowPR struct {
	Number     int    `json:"number"`
	IsDraft    bool   `json:"isDraft"`
	HeadRefOid string `json:"headRefOid"`
	Commits    []struct {
		Oid           string    `json:"oid"`
		CommittedDate time.Time `json:"committedDate"`
	} `json:"commits"`
	Comments []struct {
		AuthorAssociation string    `json:"authorAssociation"`
		Body              string    `json:"body"`
		CreatedAt         time.Time `json:"createdAt"`
	} `json:"comments"`
	Reviews []struct {
		AuthorAssociation string    `json:"authorAssociation"`
		State             string    `json:"state"`
		SubmittedAt       time.Time `json:"submittedAt"`
		Commit            struct {
			Oid string `json:"oid"`
		} `json:"commit"`
	} `json:"reviews"`
	StatusCheckRollup []pipeline.GHCheck `json:"statusCheckRollup"`
}

func parseFlowPulls(out []byte) map[int]*pipeline.GHPull {
	var list []flowPR
	if err := json.Unmarshal(out, &list); err != nil {
		return nil
	}
	pulls := map[int]*pipeline.GHPull{}
	for _, g := range list {
		if g.Number <= 0 {
			continue
		}
		pull := &pipeline.GHPull{Number: g.Number, IsDraft: g.IsDraft, HeadRefOid: commitID(g.HeadRefOid)}
		for _, c := range g.Commits {
			if oid := commitID(c.Oid); oid != "" {
				pull.Commits = append(pull.Commits, pipeline.GHCommit{Oid: oid, CommittedDate: c.CommittedDate})
			}
		}
		for _, c := range g.Comments {
			pull.Comments = append(pull.Comments, pipeline.GHComment{AuthorAssociation: word(c.AuthorAssociation),
				Body: stampLine(c.Body), CreatedAt: c.CreatedAt})
		}
		for _, r := range g.Reviews {
			pull.Reviews = append(pull.Reviews, pipeline.GHReview{AuthorAssociation: word(r.AuthorAssociation), State: word(r.State),
				SubmittedAt: r.SubmittedAt, Commit: pipeline.GHRef{Oid: commitID(r.Commit.Oid)}})
		}
		for _, c := range g.StatusCheckRollup {
			pull.StatusCheckRollup = append(pull.StatusCheckRollup, pipeline.GHCheck{Typename: word(c.Typename),
				Name: common.CleanLine(c.Name, 60), Context: common.CleanLine(c.Context, 60),
				Status: word(c.Status), Conclusion: word(c.Conclusion), State: word(c.State)})
		}
		pulls[g.Number] = pull
	}
	return pulls
}

func commitID(s string) string {
	if len(s) != pipeline.FullCommitLen {
		return ""
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return ""
		}
	}
	return strings.ToLower(s)
}

func word(s string) string {
	if len(s) > 40 {
		return ""
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !('A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || c == '_') {
			return ""
		}
	}
	return s
}

func stampLine(body string) string {
	line, _, _ := strings.Cut(body, "\n")
	if len(line) > pipeline.StampMaxLine+1 {
		line = line[:pipeline.StampMaxLine+1]
	}
	return line
}

// errTooLong is a gh call that ran past its timeout.
var errTooLong = errors.New("gh took too long")

// ghPR is the JSON gh pr list --json writes for one pull request.
type ghPR struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	UpdatedAt time.Time `json:"updatedAt"`
	Comments  []struct {
		ID        string    `json:"id"`
		Body      string    `json:"body"`
		CreatedAt time.Time `json:"createdAt"`
	} `json:"comments"`
	Files []struct {
		Path string `json:"path"`
	} `json:"files"`
	HeadRefName string `json:"headRefName"`
	IsDraft     bool   `json:"isDraft"`
}

// maxGHFiles is how many changed files gh lists for one pull request; a
// pull request with that many or more has files that are not in the list.
const maxGHFiles = 100

// place is where a project's folder is inside its repository.
type place struct{ id, name, rel string }

// projectOf picks the project of a pull request from the files it changes:
// the project with the deepest folder that holds every one of them. When none
// does (the files span projects, or none are listed, or gh cut the list), it
// is the project at the repository's top if there is one, else the
// repository's short name with no project id.
func projectOf(places []place, files []string, repo string) (id, name string) {
	best, bestDepth := -1, -1
	top := -1
	for i, pl := range places {
		rel := strings.Trim(filepath.ToSlash(filepath.Clean(pl.rel)), "/")
		if rel == "." {
			rel = ""
		}
		if rel == "" && top < 0 {
			top = i
		}
		if len(files) == 0 || len(files) >= maxGHFiles {
			continue
		}
		depth := 0
		if rel != "" {
			depth = strings.Count(rel, "/") + 1
		}
		all := true
		for _, f := range files {
			if rel != "" && !strings.HasPrefix(f, rel+"/") {
				all = false
				break
			}
		}
		if all && depth > bestDepth {
			best, bestDepth = i, depth
		}
	}
	if best < 0 {
		best = top
	}
	if best < 0 {
		return "", repoShortName(repo)
	}
	return places[best].id, places[best].name
}

// parsePRs reads gh's answer for one repository. Every word is cleaned to one
// line; an address that is not this repository's github.com pull request page
// is dropped (o then refuses).
func parsePRs(out []byte, repo string) ([]PR, [][]string, error) {
	var list []ghPR
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, nil, err
	}
	prs := make([]PR, 0, len(list))
	files := make([][]string, 0, len(list))
	for _, g := range list {
		if g.Number <= 0 {
			continue
		}
		p := PR{Repo: repo, Number: g.Number, Title: common.CleanLine(g.Title, 200), Updated: g.UpdatedAt,
			HeadRef: common.CleanLine(g.HeadRefName, 200), Draft: g.IsDraft}
		// gh was asked about this repository (-R), so the name in its
		// address is GitHub's own spelling of it: another case, or the new
		// name after a rename or a transfer. That name is kept; the address
		// must still be a github.com pull request page with this number.
		if owner, name, n, ok := ParsePRURL(g.URL); ok && n == g.Number {
			p.Repo, p.URL = owner+"/"+name, g.URL
		}
		for _, c := range g.Comments {
			if p.CommentID == "" || c.CreatedAt.After(p.CommentAt) {
				p.CommentID, p.CommentAt = common.CleanLine(c.ID, 100), c.CreatedAt
				p.Comment = FirstLine(c.Body, 200)
			}
		}
		var fs []string
		for _, f := range g.Files {
			fs = append(fs, f.Path)
		}
		prs = append(prs, p)
		files = append(files, fs)
	}
	return prs, files, nil
}

// prURL is a github.com pull request page, nothing before or after it.
var prURL = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)/pull/([1-9][0-9]{0,9})$`)

// ParsePRURL reads owner, name and number out of a github.com pull request
// address; ok is false for anything else.
func ParsePRURL(url string) (owner, name string, number int, ok bool) {
	m := prURL.FindStringSubmatch(url)
	if m == nil || m[1] == "." || m[1] == ".." || m[2] == "." || m[2] == ".." {
		return "", "", 0, false
	}
	n, err := strconv.Atoi(m[3])
	if err != nil {
		return "", "", 0, false
	}
	return m[1], m[2], n, true
}

// PRURLOK reports whether url is the github.com page of pull request number
// of repo (owner/name, case ignored): what o is allowed to open.
func PRURLOK(url, repo string, number int) bool {
	owner, name, n, ok := ParsePRURL(url)
	return ok && n == number && strings.EqualFold(owner+"/"+name, repo)
}

// folderInRepo is where the folder is inside its repository, relative to the
// repository's top, read with the hardened git of internal/gitwork (local
// only, no network).
func folderInRepo(ctx context.Context, dir string) (string, bool) {
	g, err := gitwork.New(dir)
	if err != nil {
		return "", false
	}
	top, err := g.RepoRoot(ctx, dir)
	if err != nil {
		return "", false
	}
	here, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	if t, err := filepath.EvalSymlinks(top); err == nil {
		top = t
	}
	rel, err := filepath.Rel(top, here)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// originRepo is the GitHub repository the folder's origin remote names, read
// with the hardened git of internal/gitwork (local only, no network).
func originRepo(ctx context.Context, dir string) string {
	g, err := gitwork.New(dir)
	if err != nil {
		return ""
	}
	url, err := g.RemoteURL(ctx, dir, "origin")
	if err != nil {
		return ""
	}
	return gitwork.GitHubRepo(url)
}

// RunHardened runs a program with no shell, in dir, with the cleaned
// environment (no AI key variables, no GIT_* variables, no GH_REPO or
// GH_HOST, which could send gh to another repository or host; no prompts, no
// colours, no update notice), stdout capped and stderr's first line kept for
// the error. It is how the inbox runs gh.
func RunHardened(ctx context.Context, dir, bin string, args ...string) ([]byte, error) {
	if dir == "" {
		dir = os.TempDir() // no project's folder: nothing there can configure the program
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	cmd.Env = append(keys.Environ(func(name string) bool {
		up := strings.ToUpper(name)
		return strings.HasPrefix(up, "GIT_") || up == "GH_REPO" || up == "GH_HOST"
	}), "GH_PROMPT_DISABLED=1", "NO_COLOR=1", "GH_NO_UPDATE_NOTIFIER=1")
	stdout := &capped{max: maxGHOutput}
	stderr := &capped{max: 4096}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, errTooLong
		}
		line, _, _ := strings.Cut(strings.TrimSpace(stderr.buf.String()), "\n")
		if line == "" {
			line = err.Error()
		}
		return nil, errors.New(common.CleanLine(line, 160))
	}
	if stdout.over {
		return nil, errors.New("gh printed too much")
	}
	return stdout.buf.Bytes(), nil
}

// capped keeps at most max bytes of what is written to it.
type capped struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room < len(p) {
		c.over = true
		if room > 0 {
			c.buf.Write(p[:room])
		}
		return len(p), nil
	}
	c.buf.Write(p)
	return len(p), nil
}
