package pipeline

import (
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 3, 4, 15, 0, 0, 0, time.UTC)

func ago(d time.Duration) time.Time { return now.Add(-d) }

// facts is one project with a GitHub repository, gh read fine.
func facts() Facts {
	return Facts{
		Projects: []Project{{ID: "p1", Name: "web", Lead: "boss", Git: GitYes, Repo: "o/web", RepoKnown: true}},
		GH:       GH{Status: GHOK, ReadAt: ago(2 * time.Minute), GoodAt: ago(2 * time.Minute)},
		Commits:  map[string]time.Time{},
		Now:      now,
	}
}

func agent(key, branch string, st AgentState) Agent {
	return Agent{Key: key, ProjectID: "p1", Name: key, Role: "agent", State: st, Branch: branch, Top: "/wt/" + branch}
}

func only(t *testing.T, f Facts) Board {
	t.Helper()
	bs := Build(f)
	if len(bs) != 1 {
		t.Fatalf("%d boards", len(bs))
	}
	return bs[0]
}

func inBlock(b Board, id BlockID) []Item {
	for _, bl := range b.Blocks {
		if bl.Block.ID == id {
			return bl.Items
		}
	}
	return nil
}

func names(items []Item) string {
	var out []string
	for _, it := range items {
		out = append(out, it.Name())
	}
	return strings.Join(out, ",")
}

// An agent on a branch with no open pull request for it is working.
func TestAnAgentOnABranchWithNoPullRequestIsWorking(t *testing.T) {
	f := facts()
	f.Agents = []Agent{agent("a", "fix-login", StateWorking)}
	b := only(t, f)
	if got := names(inBlock(b, Working)); got != "fix-login" {
		t.Errorf("working = %q", got)
	}
	if b.Empty || len(b.Items()) != 1 {
		t.Errorf("board %+v", b)
	}
}

// A draft pull request is in draft, an open one that is not a draft is ready
// for review, whether an agent is on it or not.
func TestDraftAndReadyComeFromTheDraftFlag(t *testing.T) {
	f := facts()
	f.Agents = []Agent{agent("a", "arbor/one", StateIdle)}
	f.PRs = []PR{
		{Repo: "o/web", Number: 1, Title: "one", HeadRef: "arbor/one", Draft: true, ProjectID: "p1", Updated: ago(time.Hour)},
		{Repo: "o/web", Number: 2, Title: "two", HeadRef: "two", ProjectID: "p1", Updated: ago(time.Hour)},
	}
	b := only(t, f)
	if got := names(inBlock(b, Draft)); got != "#1 one" {
		t.Errorf("draft = %q", got)
	}
	if got := names(inBlock(b, Ready)); got != "#2 two" {
		t.Errorf("ready = %q", got)
	}
	if got := names(inBlock(b, Working)); got != "" {
		t.Errorf("working = %q: the agent's branch has a pull request", got)
	}
	one, _ := b.Find(inBlock(b, Draft)[0].ID)
	if !one.Linked || len(one.Agents) != 1 || one.Branch != "arbor/one" {
		t.Errorf("the link is not marked as a guess or lost its agent: %+v", one)
	}
	two := inBlock(b, Ready)[0]
	if two.Linked || len(two.Agents) != 0 || two.Mark() != "·" {
		t.Errorf("a pull request nobody is on: %+v", two)
	}
}

// Work whose agent needs you moves to the side path, remembers where it came
// from, and the side path's arrow is drawn only from that block.
func TestNeedsYouIsASidePathFromWhereTheWorkWas(t *testing.T) {
	f := facts()
	f.Agents = []Agent{agent("a", "arbor/one", StateNeedsYou), agent("b", "quiet", StateWorking)}
	f.PRs = []PR{{Repo: "O/Web", Number: 1, Title: "one", HeadRef: "arbor/one", ProjectID: "p1"}}
	b := only(t, f)
	needs := inBlock(b, NeedsYou)
	if len(needs) != 1 || needs[0].From != Ready || needs[0].Mark() != "◆" {
		t.Fatalf("needs you = %+v", needs)
	}
	var asides []Edge
	for _, e := range b.Edges {
		if e.Kind == Aside {
			asides = append(asides, e)
		}
	}
	if len(asides) != 1 || asides[0].From != Ready || asides[0].To != NeedsYou {
		t.Errorf("side paths %+v, want one from ready for review", asides)
	}
	f.Agents[0].State = StateIdle
	b = only(t, f)
	for _, e := range b.Edges {
		if e.Kind == Aside {
			t.Errorf("a side path with nothing on it: %+v", e)
		}
	}
}

// Two pull requests from one branch (to different base branches) are two
// pieces of work, each linked to the branch's agent.
func TestEveryPullRequestOfABranchHasItsAgent(t *testing.T) {
	f := facts()
	f.Agents = []Agent{agent("a", "arbor/one", StateWorking)}
	f.PRs = []PR{
		{Repo: "o/web", Number: 1, Title: "to main", HeadRef: "arbor/one", ProjectID: "p1"},
		{Repo: "o/web", Number: 2, Title: "to release", HeadRef: "arbor/one", Draft: true, ProjectID: "p1"},
	}
	b := only(t, f)
	items := b.Items()
	if len(items) != 2 {
		t.Fatalf("items %+v", items)
	}
	for _, it := range items {
		if !it.Linked || len(it.Agents) != 1 || it.Agents[0].Key != "a" || it.Branch != "arbor/one" {
			t.Errorf("%s is not linked to the branch's agent: %+v", it.Name(), it)
		}
	}
	if names(inBlock(b, Ready)) != "#1 to main" || names(inBlock(b, Draft)) != "#2 to release" {
		t.Errorf("blocks: ready %q, draft %q", names(inBlock(b, Ready)), names(inBlock(b, Draft)))
	}
}

// Two agents on the same branch of the same repository are one piece of
// work, both listed; an agent of another project on it is named.
func TestOneBranchIsOneItemWithAllItsAgents(t *testing.T) {
	f := facts()
	f.Projects = append(f.Projects, Project{ID: "p2", Name: "web-docs", Git: GitYes, Repo: "o/web", RepoKnown: true})
	other := agent("c", "shared", StateIdle)
	other.ProjectID = "p2"
	lead := agent("lead", "shared", StateIdle)
	lead.Role = "lead"
	f.Agents = []Agent{agent("z", "shared", StateWorking), lead, other}
	bs := Build(f)
	if len(bs) != 2 {
		t.Fatalf("%d boards", len(bs))
	}
	items := bs[0].Items()
	if len(items) != 1 || len(items[0].Agents) != 3 {
		t.Fatalf("items %+v", items)
	}
	if items[0].Agents[0].Role != "lead" {
		t.Errorf("the lead is not first: %+v", items[0].Agents)
	}
	if strings.Join(items[0].Others, ",") != "web-docs" {
		t.Errorf("others %q", items[0].Others)
	}
	if len(bs[1].Items()) != 0 {
		t.Errorf("the same work shows twice: %+v", bs[1].Items())
	}
	if items[0].Mark() != "●" {
		t.Errorf("mark %q", items[0].Mark())
	}
}

// Without a GitHub repository the identity is the project and the branch.
func TestWithoutARepositoryTheProjectNamesTheWork(t *testing.T) {
	f := facts()
	f.Projects[0].Repo = ""
	f.Agents = []Agent{agent("a", "x", StateIdle)}
	b := only(t, f)
	if it := b.Items(); len(it) != 1 || !strings.HasPrefix(it[0].ID, "p\x00p1\x00") {
		t.Errorf("items %+v", it)
	}
	if len(b.Notes) != 1 || b.Notes[0] != NoteNoRemote {
		t.Errorf("notes %q", b.Notes)
	}
}

// A pull request with no agent whose files belong to no project is put in
// the project that pushes to its repository, said as a guess.
func TestAPullRequestOfNoProjectGoesToItsRepositorysProject(t *testing.T) {
	f := facts()
	f.PRs = []PR{{Repo: "o/web", Number: 5, Title: "stray", HeadRef: "stray"}}
	b := only(t, f)
	if it := inBlock(b, Ready); len(it) != 1 || !it[0].ByRepo {
		t.Errorf("ready %+v", it)
	}
}

// Agents in the project folder itself are counted in one line, not items.
func TestAgentsInTheProjectFolderAreCountedNotShown(t *testing.T) {
	f := facts()
	f.Agents = []Agent{agent("a", "", StateWorking), agent("b", "", StateIdle)}
	b := only(t, f)
	if b.InFolder != 2 || len(b.Items()) != 0 || !b.Empty {
		t.Errorf("board %+v", b)
	}
	want := []string{"2 agents work in the project folder itself, not on a branch of its own", NoteNothing}
	if strings.Join(b.Notes, "|") != strings.Join(want, "|") {
		t.Errorf("notes %q", b.Notes)
	}
}

func TestNotAGitRepositorySaysSo(t *testing.T) {
	f := facts()
	f.Projects[0].Git = GitNo
	f.Agents = []Agent{agent("a", "x", StateWorking)}
	b := only(t, f)
	if !b.NoGit || len(b.Blocks) != 0 || len(b.Notes) != 1 || b.Notes[0] != NoteNotGit || b.Agents != 1 {
		t.Errorf("board %+v", b)
	}
}

func TestNothingInFlightSaysSo(t *testing.T) {
	b := only(t, facts())
	if !b.Empty || len(b.Notes) != 1 || b.Notes[0] != NoteNothing {
		t.Errorf("board %+v", b)
	}
	if len(b.Blocks) != 4 {
		t.Errorf("the blocks are drawn even when empty: %d", len(b.Blocks))
	}
}

func TestNoLeadIsShownNotGuessed(t *testing.T) {
	f := facts()
	f.Projects[0].Lead = ""
	if b := only(t, f); b.Project.Lead != "" {
		t.Errorf("lead %q", b.Project.Lead)
	}
}

// Each way the pull request read can go has its own line; when gh is
// missing or offline the agents' branches still show.
func TestTheGitHubLines(t *testing.T) {
	cases := []struct {
		gh   GH
		want string
	}{
		{GH{Status: GHNotRead}, NoteNotRead},
		{GH{Status: GHMissing}, "gh is not installed; pull requests unknown, so branches with an agent show under working"},
		{GH{Status: GHNotLogged}, "gh is not logged in (gh auth login); pull requests unknown, so branches with an agent show under working"},
		{GH{Status: GHUnreachable, GoodAt: ago(40 * time.Minute)}, "gh could not reach GitHub; showing the read from 40m ago"},
		{GH{Status: GHUnreachable}, "gh could not reach GitHub; no good read yet; pull requests unknown, so branches with an agent show under working"},
		{GH{Status: GHOK, Note: "gh could not list o/api (boom)"}, "gh could not list o/api (boom)"},
	}
	for _, c := range cases {
		f := facts()
		f.GH = c.gh
		f.Agents = []Agent{agent("a", "x", StateWorking)}
		b := only(t, f)
		if len(b.Notes) != 1 || b.Notes[0] != c.want {
			t.Errorf("%+v: notes %q, want %q", c.gh, b.Notes, c.want)
		}
		if got := names(inBlock(b, Working)); got != "x" {
			t.Errorf("%+v: working %q", c.gh, got)
		}
	}
}

// Until the agents' branches have been read nothing is counted.
func TestReadingCountsNothingYet(t *testing.T) {
	f := facts()
	f.Reading = true
	f.Agents = []Agent{agent("a", "", StateWorking)}
	b := only(t, f)
	if b.InFolder != 0 || b.Empty || len(b.Notes) == 0 || b.Notes[0] != NoteReading {
		t.Errorf("board %+v", b)
	}
}

// The age is since the last commit or the pull request's last update,
// whichever is later, and the newest moves come first.
func TestLastMoveIsTheLaterOfCommitAndUpdate(t *testing.T) {
	f := facts()
	f.Agents = []Agent{agent("a", "old", StateIdle), agent("b", "new", StateIdle), agent("c", "pr", StateIdle)}
	f.Commits = map[string]time.Time{"/wt/old": ago(3 * time.Hour), "/wt/new": ago(5 * time.Minute), "/wt/pr": ago(4 * time.Hour)}
	f.PRs = []PR{{Repo: "o/web", Number: 9, HeadRef: "pr", Updated: ago(time.Hour), ProjectID: "p1"}}
	b := only(t, f)
	if got := names(inBlock(b, Working)); got != "new,old" {
		t.Errorf("working order %q", got)
	}
	pr := inBlock(b, Ready)[0]
	if !pr.LastMove.Equal(ago(time.Hour)) || !pr.LastCommit.Equal(ago(4*time.Hour)) {
		t.Errorf("pr item %+v", pr)
	}
	if Age(now, pr.LastMove) != "1h" || Ago(now, ago(30*time.Second)) != "now" || Age(now, time.Time{}) != "" || Age(now, ago(72*time.Hour)) != "3d" {
		t.Error("ages")
	}
}

// The strip may say "no open pull request" only when a good read listed
// the repository in full; in every other case the pull request is not known.
func TestPullRequestUnknownUnlessAGoodReadListedTheRepository(t *testing.T) {
	cases := []struct {
		what    string
		gh      GH
		repo    string
		unknown bool
	}{
		{"a good read", GH{Status: GHOK}, "o/web", false},
		{"the last good read, GitHub unreachable now", GH{Status: GHUnreachable, GoodAt: ago(time.Hour)}, "o/web", false},
		{"before the first read", GH{Status: GHNotRead}, "o/web", true},
		{"gh missing", GH{Status: GHMissing}, "o/web", true},
		{"gh not logged in", GH{Status: GHNotLogged}, "o/web", true},
		{"never a good read", GH{Status: GHUnreachable}, "o/web", true},
		{"its list failed", GH{Status: GHOK, Unsure: map[string]bool{"o/web": true}}, "O/Web", true},
		{"its list came back full", GH{Status: GHOK, Unsure: map[string]bool{"o/web": true}, Full: map[string]bool{"o/web": true}}, "o/web", true},
		{"another repository's list failed", GH{Status: GHOK, Unsure: map[string]bool{"o/api": true}}, "o/web", false},
		{"no GitHub remote", GH{Status: GHOK}, "", true},
	}
	for _, c := range cases {
		f := facts()
		f.GH = c.gh
		f.Projects[0].Repo = c.repo
		f.Agents = []Agent{agent("a", "x", StateWorking)}
		it := only(t, f).Items()
		if len(it) != 1 || it[0].PRUnknown != c.unknown {
			t.Errorf("%s: items %+v, want PRUnknown %v", c.what, it, c.unknown)
		}
		f.Agents = nil
		b := only(t, f)
		want := NoteNothing
		if c.unknown {
			want = NoteNothingSeen
		}
		if b.Notes[len(b.Notes)-1] != want {
			t.Errorf("%s: nothing in flight says %q, want %q", c.what, b.Notes[len(b.Notes)-1], want)
		}
	}
	f := facts()
	f.GH = GH{Status: GHOK, Unsure: map[string]bool{"o/web": true}, Full: map[string]bool{"o/web": true}}
	if b := only(t, f); b.Notes[0] != "only the most recent open pull requests of o/web were read; a branch may have one not shown" {
		t.Errorf("a full list is not said: %q", b.Notes)
	}
	for _, bl := range only(t, f).Blocks {
		if want := map[BlockID]string{Working: "no agent on a branch", Draft: "not known", Ready: "not known", NeedsYou: "nothing waits on you"}[bl.Block.ID]; bl.Block.Empty != want {
			t.Errorf("%s says %q when empty, want %q", bl.Block.ID, bl.Block.Empty, want)
		}
	}
	f.GH = GH{Status: GHOK}
	for _, bl := range only(t, f).Blocks {
		if bl.Block.ID == Ready && bl.Block.Empty != "none open" {
			t.Errorf("ready for review after a good read says %q", bl.Block.Empty)
		}
	}
	f.PRs = []PR{{Repo: "o/web", Number: 3, HeadRef: "x", ProjectID: "p1"}}
	f.Agents = []Agent{agent("a", "x", StateWorking)}
	if it := only(t, f).Items(); it[0].PRUnknown {
		t.Error("work with a pull request is never unknown")
	}
}

// An agent in a worktree on a detached HEAD is said as that, not as working
// in the project folder.
func TestADetachedHeadIsSaidAsOne(t *testing.T) {
	f := facts()
	d := agent("d", "", StateWorking)
	d.Detached = true
	f.Agents = []Agent{d, agent("a", "", StateIdle)}
	b := only(t, f)
	want := []string{"1 agent works in the project folder itself, not on a branch of its own", "1 agent works in a worktree on a detached HEAD, on no branch", NoteNothing}
	if b.InFolder != 1 || b.Detached != 1 || strings.Join(b.Notes, "|") != strings.Join(want, "|") {
		t.Errorf("board %+v", b)
	}
}

// The graph is data: a block added to it is drawn and filled without any
// other change (the next slice's steps).
func TestTheGraphIsData(t *testing.T) {
	g := ArborSteps()
	g.Blocks = append(g.Blocks[:3:3], Block{ID: "merged", Place: Main}, g.Blocks[3])
	f := facts()
	b := BuildOn(g, f)[0]
	if len(b.Blocks) != 5 || b.Blocks[3].Block.ID != "merged" {
		t.Errorf("blocks %+v", b.Blocks)
	}
}
