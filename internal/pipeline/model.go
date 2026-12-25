package pipeline

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---- the steps ----

// BlockID names a step.
type BlockID string

// Arbor's own steps: the ones it can observe today.
const (
	Working  BlockID = "working"
	Draft    BlockID = "draft"
	Ready    BlockID = "ready for review"
	NeedsYou BlockID = "needs you"
)

// Place says where a block is drawn: on the main row, in flow order, or on
// the row of side paths under it.
type Place int

// The places.
const (
	Main Place = iota
	Side
)

// Block is one step of a Graph.
type Block struct {
	ID    BlockID
	Place Place
	// Empty is what the block says when no work is in it; EmptyUnknown what
	// it says instead when the project's pull requests are not known (""
	// for Empty: a block that does not come from pull requests).
	Empty, EmptyUnknown string
	Col, Row            int
	NoSelect            bool
}

// EdgeKind is how an arrow is drawn.
type EdgeKind int

// The kinds of arrow.
const (
	Flow  EdgeKind = iota // the usual way work moves on: a solid arrow
	Aside                 // a side path: a dashed arrow
	Loop
)

// Edge is an arrow from one block to another.
type Edge struct {
	From, To BlockID
	Kind     EdgeKind
	Label    string
}

// Graph is the steps and the arrows between them.
type Graph struct {
	Blocks []Block
	Edges  []Edge
}

// ArborSteps is the graph of the steps Arbor observes by itself: working,
// draft and ready for review on the main row, needs you as a side path. The
// side path's arrows are added per board, only from the blocks the work that
// needs you came from.
func ArborSteps() Graph {
	return Graph{
		Blocks: []Block{
			{ID: Working, Place: Main, Empty: "no agent on a branch"},
			{ID: Draft, Place: Main, Empty: "no draft", EmptyUnknown: "not known"},
			{ID: Ready, Place: Main, Empty: "none open", EmptyUnknown: "not known"},
			{ID: NeedsYou, Place: Side, Empty: "nothing waits on you"},
		},
		Edges: []Edge{
			{From: Working, To: Draft, Kind: Flow},
			{From: Draft, To: Ready, Kind: Flow},
		},
	}
}

// ---- the facts ----

// AgentState is an agent's state, in the list's own words.
type AgentState int

// The states.
const (
	StateIdle AgentState = iota
	StateWorking
	StateNeedsYou
)

// Agent is one live agent, as the app read it from the list.
type Agent struct {
	Key       string // the list's row key
	LeadKey   string // a crew worker's lead's row key ("" otherwise)
	ProjectID string
	Name      string // cleaned
	Role      string // "lead", "worker" or "agent"
	State     AgentState
	Words     string // its state in the list's words ("work", "idle", "BLOCKED"), cleaned
	// Branch is the branch of its own it works on; "" for an agent in the
	// project folder itself (or a folder in no repository).
	Branch string
	// Top is the top of the work tree it works in ("" when unknown): the
	// folder its last commit is read in.
	Top string
	// Detached is true for an agent in a worktree of its own whose HEAD is
	// on no branch (a detached HEAD): it has no Branch, and it is not in the
	// project folder either.
	Detached bool
	Head     string
	Program  string
	Model    string
	Work     *BranchWork
	Pushed   string
}

type BranchWork struct {
	On      string
	Started string
	Made    []string
	Unread  bool
}

// PR is one open pull request, as the inbox's read found it.
type PR struct {
	Repo      string // owner/name
	Number    int
	Title     string // cleaned
	URL       string
	HeadRef   string // cleaned
	Draft     bool
	ProjectID string // the project its files belong to ("" when none does)
	Updated   time.Time
	Pull      *GHPull
}

// GitState says whether a project's folder is in a git repository.
type GitState int

// The git states.
const (
	GitUnknown GitState = iota // not looked at yet
	GitYes
	GitNo
)

// Project is one project of the list.
type Project struct {
	ID, Name string
	Lead     string // the lead's name, "" for none
	Git      GitState
	// Repo is the GitHub repository its folder's origin names ("" for
	// none); RepoKnown is false when no read said (gh missing, not read).
	Repo      string
	RepoKnown bool
}

// GHStatus is how the last pull request read went.
type GHStatus int

// The read's outcomes.
const (
	GHNotRead     GHStatus = iota // no read has ended yet
	GHOK                          // it reached GitHub (Note may still name a repository it could not list)
	GHMissing                     // gh is not installed
	GHNotLogged                   // gh is not logged in
	GHUnreachable                 // it could not reach GitHub: the last good read's pull requests stay
)

// GH is the pull request read the facts come from.
type GH struct {
	Status GHStatus
	Note   string    // the read's own line (cleaned), "" for none
	ReadAt time.Time // when the last read ended
	GoodAt time.Time // when the last read that reached GitHub ended
	// Unsure names (owner/name, lower case) the repositories whose list
	// failed or came back full: a branch with no pull request listed there
	// may still have one. Full names the ones that came back full.
	Unsure, Full map[string]bool
}

// Facts is everything a board is made from.
type Facts struct {
	Projects []Project
	Agents   []Agent
	PRs      []PR
	GH       GH
	// Commits is the last commit time of each work tree, by its top.
	Commits map[string]time.Time
	// Reading is true until the first read of the agents' branches ended:
	// no agent is counted yet.
	Reading bool
	Now     time.Time

	FlowRead      bool
	Merged        []MergedPR
	MergedFull    map[string]bool
	MergedUnknown map[string]bool
	Helpers       []HelperFact
	Questions     []LeadQuestion
}

// ---- the boards ----

// Item is one piece of work.
type Item struct {
	// ID is its identity: the project, the repository (or the project's
	// folder when it has none) and the branch, or the pull request's number
	// when no agent is on it.
	ID        string
	ProjectID string
	Repo      string
	Branch    string
	PR        *PR
	// Linked is true when PR was linked to the branch by the branch's name
	// (the pull request's head branch): a guess, said as one.
	Linked bool
	// ByRepo is true when a pull request with no agent was put in this
	// project only because the project pushes to its repository.
	ByRepo bool
	Agents []Agent
	Block  BlockID
	// From is the block the work would be in if nothing needed you (for an
	// item in NeedsYou).
	From BlockID
	// LastCommit is the newest commit time of its agents' work trees;
	// LastMove is the later of that and the pull request's last update.
	LastCommit time.Time
	LastMove   time.Time
	// Others are the names of other projects whose agents are on it too.
	Others []string
	// PRUnknown is true for work with no pull request listed when Arbor
	// cannot tell it has none: the pull requests were not read (gh missing,
	// not logged in, no good read yet, no GitHub remote), or its
	// repository's list failed or came back full.
	PRUnknown bool
	PRUnsure  bool

	Flow   *Placement
	Head   string
	Checks []string
	Need   *Need
}

// Name is how the item is called: the pull request's number and title, or
// the branch.
func (it Item) Name() string {
	if it.PR == nil && it.Need != nil {
		return it.Need.Name
	}
	if it.PR != nil {
		s := "#" + strconv.Itoa(it.PR.Number)
		if it.PR.Title != "" {
			s += " " + it.PR.Title
		}
		return s
	}
	return it.Branch
}

func (it Item) Label() string {
	if it.PR == nil && strings.HasPrefix(it.Branch, "worktree-agent-") && len(it.Agents) > 0 && strings.TrimSpace(it.Agents[0].Name) != "" {
		return it.Agents[0].Name
	}
	return it.Name()
}

// Mark is the one character that says who is on it: ◆ an agent asks you, ●
// an agent works, ○ its agents are idle, · nobody is on it.
func (it Item) Mark() string {
	if len(it.Agents) == 0 && it.Need != nil {
		return "◆"
	}
	if len(it.Agents) == 0 {
		return "·"
	}
	mark := "○"
	for _, a := range it.Agents {
		switch a.State {
		case StateNeedsYou:
			return "◆"
		case StateWorking:
			mark = "●"
		case StateIdle:
		}
	}
	return mark
}

// BlockItems is a block of a board and the work in it.
type BlockItems struct {
	Block Block
	Items []Item
}

// Board is one project's diagram.
type Board struct {
	Project Project
	Blocks  []BlockItems // the graph's blocks, in its order
	Edges   []Edge       // the graph's arrows and the side paths that are in use
	// Notes are the honest lines: what could not be read, and why.
	Notes []string
	// InFolder is how many live agents work in the project folder itself,
	// not on a branch of their own (they are not items); Detached how many
	// work in a worktree of their own on a detached HEAD (no branch either).
	InFolder, Detached int
	// NoGit is true when the project's folder is not in a git repository:
	// the board has no blocks then.
	NoGit bool
	// Empty is true when nothing is in flight.
	Empty bool
	// Agents is how many live agents the project has in all.
	Agents int

	Flow      *FlowInfo
	Elsewhere bool
}

// Items is every item of the board in reading order: the main row's
// blocks left to right, then the side paths.
func (b Board) Items() []Item {
	var out []Item
	for _, place := range []Place{Main, Side} {
		for _, bl := range b.Blocks {
			if bl.Block.Place == place && !bl.Block.NoSelect {
				out = append(out, bl.Items...)
			}
		}
	}
	return out
}

// Find is the item with this id.
func (b Board) Find(id string) (Item, bool) {
	for _, it := range b.Items() {
		if it.ID == id {
			return it, true
		}
	}
	return Item{}, false
}

// The honest lines. Each says what was observed, never a verdict.
const (
	NoteNotGit   = "not a git repository: work here has no branches to follow"
	NoteNoRemote = "no GitHub remote: pull requests are not read"
	NoteNotRead  = "pull requests not read yet"
	NoteReading  = "reading which branch each agent is on…"
	NoteNothing  = "no agent on a branch of its own and no open pull request in this project"
	// NoteNothingSeen is NoteNothing when the pull requests are not known.
	NoteNothingSeen = "no agent on a branch of its own, and no open pull request seen in this project"
	notePRsUnknown  = "; pull requests unknown, so branches with an agent show under working"
)

// Build makes one board per project, in the order the projects are given,
// on the graph of Arbor's own steps.
func Build(f Facts) []Board {
	return BuildOn(ArborSteps(), f)
}

// BuildOn is Build on a given graph. The graph must have the blocks Working,
// Draft, Ready and NeedsYou for the work this slice observes.
func BuildOn(g Graph, f Facts) []Board {
	got := gather(f)
	var boards []Board
	for _, p := range f.Projects {
		boards = append(boards, got.board(g, f, p, got.perProject[p.ID]))
	}
	return boards
}

type gathered struct {
	perProject                 map[string][]Item
	folder, detached, agentsOf map[string]int
}

func gather(f Facts) gathered {
	names := map[string]string{}
	projects := map[string]Project{}
	for _, p := range f.Projects {
		names[p.ID] = p.Name
		projects[p.ID] = p
	}
	// Pull requests by repository and head branch, for the links.
	type prKey struct{ repo, head string }
	byHead := map[prKey][]int{}
	byCommit := map[prKey]string{}
	listed, unread := map[prKey]bool{}, map[string]bool{}
	for i, pr := range f.PRs {
		repo := strings.ToLower(pr.Repo)
		if pr.Pull == nil || pr.Pull.HeadRefOid == "" {
			unread[repo] = true
		} else {
			listed[prKey{repo, pr.Pull.HeadRefOid}] = true
			for _, c := range pr.Pull.Commits {
				listed[prKey{repo, c.Oid}] = true
			}
			if pr.HeadRef != "" {
				byCommit[prKey{repo, pr.Pull.HeadRefOid}] = pr.HeadRef
			}
		}
		if pr.HeadRef != "" {
			k := prKey{strings.ToLower(pr.Repo), pr.HeadRef}
			byHead[k] = append(byHead[k], i)
		}
	}
	merged := map[prKey]bool{}
	for _, m := range f.Merged {
		merged[prKey{strings.ToLower(m.Repo), m.HeadRef}] = true
	}
	find := func(a Agent, repo string) (branch string, idx []int, unsure bool) {
		names := []string{a.Branch}
		if w := a.Work; w != nil {
			if w.On != "" && w.On != a.Branch {
				names = []string{w.On, a.Branch}
			}
			for i := len(w.Made) - 1; i >= 0; i-- {
				if name := byCommit[prKey{repo, w.Made[i]}]; name != "" {
					names = append(names, name)
					break
				}
			}
		}
		if a.Pushed != "" {
			names = append(names, a.Pushed)
		}
		for _, name := range names {
			if idx := byHead[prKey{repo, name}]; len(idx) > 0 {
				return name, idx, false
			}
		}
		for _, name := range names {
			if name != "" && merged[prKey{repo, name}] {
				return name, nil, false
			}
		}
		if w := a.Work; w != nil {
			unsure = w.Unread || a.Pushed != "" || unread[repo]
			for _, oid := range append([]string{a.Head, w.Started}, w.Made...) {
				unsure = unsure || oid != "" && listed[prKey{repo, oid}]
			}
		}
		return a.Branch, nil, unsure
	}
	used := map[int]bool{} // pull requests linked to an agent's branch
	items := map[string]*Item{}
	var order []string
	folder, detached := map[string]int{}, map[string]int{}
	agentsOf := map[string]int{}
	for _, a := range f.Agents {
		p, ok := projects[a.ProjectID]
		if !ok {
			continue
		}
		agentsOf[p.ID]++
		if f.Reading || p.Git == GitNo {
			continue
		}
		if a.Branch == "" {
			if a.Detached {
				detached[p.ID]++
			} else {
				folder[p.ID]++
			}
			continue
		}
		// The branch is one piece of work; with no pull request its id is
		// the branch's, with pull requests from it (usually one; several
		// when they target different base branches) each is a piece of work
		// of its own, every one with the branch's agents on it.
		var ids []string
		links := map[string]int{}
		branch, unsure := a.Branch, false
		if p.Repo != "" {
			var idx []int
			branch, idx, unsure = find(a, strings.ToLower(p.Repo))
			for k, i := range idx {
				id := "r\x00" + strings.ToLower(p.Repo) + "\x00" + branch
				if k > 0 {
					id = "pr\x00" + strings.ToLower(f.PRs[i].Repo) + "\x00" + strconv.Itoa(f.PRs[i].Number)
				}
				ids = append(ids, id)
				links[id] = i
			}
			if len(idx) == 0 {
				ids = append(ids, "r\x00"+strings.ToLower(p.Repo)+"\x00"+branch)
			}
		} else {
			ids = append(ids, "p\x00"+p.ID+"\x00"+a.Branch)
		}
		for _, id := range ids {
			it := items[id]
			if it == nil {
				it = &Item{ID: id, ProjectID: p.ID, Repo: p.Repo, Branch: a.Branch}
				if len(links) == 0 {
					it.Branch = branch
				}
				if i, ok := links[id]; ok {
					pr := f.PRs[i]
					it.PR, it.Linked = &pr, true
					used[i] = true
					if _, ok := projects[pr.ProjectID]; ok && pr.ProjectID != "" {
						it.ProjectID = pr.ProjectID // drawn in its pull request's project
					}
				}
				items[id] = it
				order = append(order, id)
			}
			it.Agents = append(it.Agents, a)
			it.PRUnsure = it.PRUnsure || unsure
			if t := f.Commits[a.Top]; a.Top != "" && t.After(it.LastCommit) {
				it.LastCommit = t
			}
		}
	}
	// Pull requests no agent is on.
	for i, pr := range f.PRs {
		if used[i] {
			continue
		}
		pid, byRepo := pr.ProjectID, false
		if _, ok := projects[pid]; !ok || pid == "" {
			pid, byRepo = "", true
			for _, p := range f.Projects {
				if p.Repo != "" && strings.EqualFold(p.Repo, pr.Repo) {
					pid = p.ID
					break
				}
			}
		}
		if pid == "" || projects[pid].Git == GitNo {
			continue
		}
		pr := pr
		id := "pr\x00" + strings.ToLower(pr.Repo) + "\x00" + strconv.Itoa(pr.Number)
		items[id] = &Item{ID: id, ProjectID: pid, Repo: pr.Repo, Branch: pr.HeadRef, PR: &pr, ByRepo: byRepo}
		order = append(order, id)
	}
	// Each item's block, its other projects and its age.
	perProject := map[string][]Item{}
	for _, id := range order {
		it := items[id]
		sort.SliceStable(it.Agents, func(i, j int) bool { return agentLess(it.Agents[i], it.Agents[j]) })
		seen := map[string]bool{}
		for _, a := range it.Agents {
			if a.ProjectID != it.ProjectID && !seen[a.ProjectID] {
				seen[a.ProjectID] = true
				it.Others = append(it.Others, names[a.ProjectID])
			}
		}
		switch {
		case it.PR == nil:
			it.Block = Working
		case it.PR.Draft:
			it.Block = Draft
		default:
			it.Block = Ready
		}
		for _, a := range it.Agents {
			if a.State == StateNeedsYou {
				it.From, it.Block = it.Block, NeedsYou
				break
			}
		}
		if it.PR == nil {
			it.PRUnknown = !prsKnown(f.GH, it.Repo)
		}
		it.LastMove = it.LastCommit
		if it.PR != nil && it.PR.Updated.After(it.LastMove) {
			it.LastMove = it.PR.Updated
		}
		perProject[it.ProjectID] = append(perProject[it.ProjectID], *it)
	}
	return gathered{perProject: perProject, folder: folder, detached: detached, agentsOf: agentsOf}
}

func (gd gathered) board(g Graph, f Facts, p Project, items []Item) Board {
	b := board(g, f, p, items, gd.folder[p.ID], gd.agentsOf[p.ID])
	b.Detached = gd.detached[p.ID]
	if b.Detached > 0 && !b.NoGit {
		agents := "1 agent works"
		if b.Detached > 1 {
			agents = strconv.Itoa(b.Detached) + " agents work"
		}
		line := agents + " in a worktree on a detached HEAD, on no branch"
		if b.Empty { // before the "nothing in flight" line
			last := b.Notes[len(b.Notes)-1]
			b.Notes = append(b.Notes[:len(b.Notes)-1], line, last)
		} else {
			b.Notes = append(b.Notes, line)
		}
	}
	return b
}

// board puts one project's items in their blocks and writes its notes.
func board(g Graph, f Facts, p Project, items []Item, inFolder, agents int) Board {
	b := Board{Project: p, InFolder: inFolder, Agents: agents}
	if p.Git == GitNo {
		b.NoGit = true
		b.Notes = []string{NoteNotGit}
		return b
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, c := items[i], items[j]
		if !a.LastMove.Equal(c.LastMove) {
			return a.LastMove.After(c.LastMove) // the newest move first
		}
		return a.ID < c.ID
	})
	from := map[BlockID]bool{}
	for _, bl := range g.Blocks {
		in := BlockItems{Block: bl}
		if bl.EmptyUnknown != "" && !prsKnown(f.GH, p.Repo) {
			in.Block.Empty = bl.EmptyUnknown
		}
		for _, it := range items {
			if it.Block == bl.ID {
				in.Items = append(in.Items, it)
				if it.Block == NeedsYou {
					from[it.From] = true
				}
			}
		}
		b.Blocks = append(b.Blocks, in)
	}
	b.Edges = append(b.Edges, g.Edges...)
	for _, bl := range g.Blocks { // a side path only from the blocks the work that needs you came from
		if bl.Place == Main && from[bl.ID] {
			b.Edges = append(b.Edges, Edge{From: bl.ID, To: NeedsYou, Kind: Aside, Label: "asks you"})
		}
	}
	if f.Reading {
		b.Notes = append(b.Notes, NoteReading)
	}
	if note := ghNote(f.GH, p, f.Now); note != "" {
		b.Notes = append(b.Notes, note)
	}
	if p.Repo != "" && f.GH.Full[strings.ToLower(p.Repo)] && (f.GH.Status == GHOK || f.GH.Status == GHUnreachable) {
		b.Notes = append(b.Notes, "only the most recent open pull requests of "+p.Repo+" were read; a branch may have one not shown")
	}
	if inFolder > 0 {
		agents := "1 agent works"
		if inFolder > 1 {
			agents = strconv.Itoa(inFolder) + " agents work"
		}
		b.Notes = append(b.Notes, agents+" in the project folder itself, not on a branch of its own")
	}
	if len(items) == 0 && !f.Reading {
		b.Empty = true
		if prsKnown(f.GH, p.Repo) {
			b.Notes = append(b.Notes, NoteNothing)
		} else {
			b.Notes = append(b.Notes, NoteNothingSeen)
		}
	}
	return b
}

// ghNote is the line that says what is known of the pull requests.
func ghNote(g GH, p Project, now time.Time) string {
	switch g.Status {
	case GHNotRead:
		return NoteNotRead
	case GHMissing:
		return "gh is not installed" + notePRsUnknown
	case GHNotLogged:
		return "gh is not logged in (gh auth login)" + notePRsUnknown
	case GHUnreachable:
		if g.GoodAt.IsZero() {
			return "gh could not reach GitHub; no good read yet" + notePRsUnknown
		}
		return "gh could not reach GitHub; showing the read from " + Ago(now, g.GoodAt)
	case GHOK:
		if p.RepoKnown && p.Repo == "" {
			return NoteNoRemote
		}
		return g.Note
	}
	return ""
}

// prsKnown reports whether a read says which pull requests repo has open:
// a read reached GitHub (now, or the last good one is shown) and listed the
// repository in full.
func prsKnown(g GH, repo string) bool {
	if repo == "" || g.Unsure[strings.ToLower(repo)] {
		return false
	}
	switch g.Status {
	case GHOK:
		return true
	case GHUnreachable:
		return !g.GoodAt.IsZero()
	case GHNotRead, GHMissing, GHNotLogged:
	}
	return false
}

// agentLess orders an item's agents: the one that needs you first, then the
// lead, then by name.
func agentLess(a, b Agent) bool {
	if (a.State == StateNeedsYou) != (b.State == StateNeedsYou) {
		return a.State == StateNeedsYou
	}
	if (a.Role == "lead") != (b.Role == "lead") {
		return a.Role == "lead"
	}
	return a.Name < b.Name
}

// Age says how long ago t was, short: "now", "5m", "2h", "3d"; "" for a
// zero time.
func Age(now, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	}
	return strconv.Itoa(int(d.Hours()/24)) + "d"
}

// Ago is Age with "ago" ("now" stays "now").
func Ago(now, t time.Time) string {
	a := Age(now, t)
	if a == "" || a == "now" {
		return a
	}
	return a + " ago"
}

func FlowSteps() Graph {
	return Graph{
		Blocks: []Block{
			{ID: Working, Place: Main, Col: 0, Empty: "no agent on a branch"},
			{ID: InReview, Place: Main, Col: 1, Row: 0, Empty: "none", EmptyUnknown: "not known"},
			{ID: InFix, Place: Main, Col: 1, Row: 1, Empty: "none", EmptyUnknown: "not known"},
			{ID: InTest, Place: Main, Col: 1, Row: 2, Empty: "none", EmptyUnknown: "not known"},
			{ID: InCheck, Place: Main, Col: 2, Row: 0, Empty: "none", EmptyUnknown: "not known"},
			{ID: YourWord, Place: Main, Col: 2, Row: 1, Empty: "none", EmptyUnknown: "not known"},
			{ID: MergedToday, Place: Main, Col: 2, Row: 2, Empty: "none", EmptyUnknown: "not known", NoSelect: true},
			{ID: NeedsYou, Place: Side, Empty: "no agent asks you anything"},
		},
		Edges: []Edge{
			{From: Working, To: InReview, Kind: Flow},
			{From: Working, To: InTest, Kind: Flow},
			{From: InReview, To: InFix, Kind: Loop, Label: "findings"},
			{From: InFix, To: InReview, Kind: Loop, Label: "again"},
			{From: InTest, To: InFix, Kind: Loop, Label: "findings"},
			{From: InFix, To: InTest, Kind: Loop, Label: "retest"},
			{From: InReview, To: InCheck, Kind: Flow},
			{From: InTest, To: InCheck, Kind: Flow},
			{From: InCheck, To: YourWord, Kind: Flow},
			{From: YourWord, To: MergedToday, Kind: Flow},
		},
	}
}

type MergedPR struct {
	Repo      string
	Number    int
	Title     string
	HeadRef   string
	ProjectID string
	MergedAt  time.Time
}

type HelperFact struct {
	ProjectID string
	Key       string
	Task      string
	Test      bool
	PRs       []int
	Since     time.Time
}

type LeadQuestion struct {
	ProjectID string
	PRs       []int
	At        time.Time
}

type FlowInfo struct {
	Header        string
	Stale         bool
	Unreachable   bool
	GoodAt        time.Time
	Fold          string
	TestBox       string
	Tested        bool
	Read          bool
	Lead          *Agent
	Helpers       int
	Waiting       int
	MergedMore    bool
	MergedUnknown bool
}

const (
	FoldMissing   = "gh is not installed"
	FoldNotLogged = "gh is not logged in (gh auth login)"
	FoldNotRead   = "not read yet"
	FoldNoReach   = "gh could not reach GitHub, and no read has reached it yet"
	FoldNoRemote  = "this project has no GitHub remote"
)

func HelperTask(task string) (test, ok bool) {
	word := task
	if i := strings.IndexAny(word, " :\t"); i >= 0 {
		word = word[:i]
	}
	switch asciiLower(word) {
	case "review", "re-review", "rereview":
		return false, true
	case "test", "tester", "retest", "re-test":
		return true, true
	}
	return false, false
}

func NamedPRs(text string) []int {
	var out []int
	seen := map[int]bool{}
	for i := 0; i < len(text); i++ {
		if text[i] != '#' || (i > 0 && isWordByte(text[i-1])) {
			continue
		}
		j := i + 1
		for j < len(text) && j-i <= 9 && text[j] >= '0' && text[j] <= '9' {
			j++
		}
		if j == i+1 || text[i+1] == '0' || (j < len(text) && isWordByte(text[j])) {
			continue
		}
		n, err := strconv.Atoi(text[i+1 : j])
		if err == nil && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

func isWordByte(c byte) bool {
	return c == '_' || c == '-' || c == '/' || ('0' <= c && c <= '9') || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
}

func hasInt(list []int, n int) bool {
	for _, v := range list {
		if v == n {
			return true
		}
	}
	return false
}

func foldWhy(g GH, p Project) string {
	switch g.Status {
	case GHMissing:
		return FoldMissing
	case GHNotLogged:
		return FoldNotLogged
	case GHNotRead:
		return FoldNotRead
	case GHUnreachable:
		if g.GoodAt.IsZero() {
			return FoldNoReach
		}
	case GHOK:
	}
	if p.RepoKnown && p.Repo == "" {
		return FoldNoRemote
	}
	return ""
}

func BuildFlow(f Facts) []Board {
	g := FlowSteps()
	got := gather(f)
	var boards []Board
	for _, p := range f.Projects {
		fold := foldWhy(f.GH, p)
		items := got.perProject[p.ID]
		if fold == "" {
			items = withMerged(f, p, items)
		}
		works := make([]Work, len(items))
		for i, it := range items {
			works[i] = workOf(f, it, fold == "")
		}
		gh := f.GH
		if fold == FoldNoRemote {
			gh = GH{Status: GHNotRead}
		}
		fb := PlaceFlow(FlowFacts{GH: gh, Now: f.Now, Work: works})
		var placed []Item
		info := &FlowInfo{Header: fb.Header, Stale: fb.Stale, Fold: fold, TestBox: fb.TestBox, Tested: fb.Tested,
			Read: f.FlowRead || fold != "", Unreachable: f.GH.Status == GHUnreachable, GoodAt: f.GH.GoodAt}
		if fold == FoldNoRemote {
			info.Header = "no GitHub remote"
		}
		for i, it := range items {
			pl := fb.Items[i]
			it.Flow = &pl
			if it.PR != nil && it.PR.Pull != nil {
				it.Head = it.PR.Pull.HeadRefOid
				if pl.ChecksSeen {
					it.Checks = checkNames(it.PR.Pull.StatusCheckRollup)
				}
			}
			if pl.HeadMoved {
				it.Head = works[i].GitHead
			}
			if fold != "" || !f.FlowRead {
				it.PRUnknown = it.PRUnknown || it.PR == nil && fold != ""
			}
			for _, blk := range pl.Blocks {
				c := it
				c.Block, c.From = blk, ""
				if blk == NeedsYou && len(pl.From) > 0 {
					c.From = pl.From[0]
				}
				placed = append(placed, c)
				if blk == NeedsYou || blk == YourWord {
					info.Waiting++
				}
			}
		}
		b := got.board(g, f, p, placed)
		if gn := ghNote(f.GH, p, f.Now); gn != "" && (fold != "" || f.GH.Status == GHUnreachable) {
			var keep []string
			for _, n := range b.Notes {
				if n != gn {
					keep = append(keep, n)
				}
			}
			b.Notes = keep
		}
		for _, a := range f.Agents {
			if a.ProjectID == p.ID && a.Role == "lead" && info.Lead == nil {
				a := a
				info.Lead = &a
			}
		}
		if info.Lead != nil {
			for _, a := range f.Agents {
				if a.Role == "worker" && a.LeadKey == info.Lead.Key {
					info.Helpers++
				}
			}
		}
		if p.Repo != "" {
			info.MergedMore = f.MergedFull[strings.ToLower(p.Repo)] && allMergedToday(f, p.Repo)
			info.MergedUnknown = f.MergedUnknown[strings.ToLower(p.Repo)]
		}
		b.Flow = info
		boards = append(boards, b)
	}
	return boards
}

func allMergedToday(f Facts, repo string) bool {
	y, mo, d := f.Now.Date()
	for _, m := range f.Merged {
		if !strings.EqualFold(m.Repo, repo) {
			continue
		}
		if my, mm, md := m.MergedAt.In(f.Now.Location()).Date(); my != y || mm != mo || md != d {
			return false
		}
	}
	return true
}

func withMerged(f Facts, p Project, items []Item) []Item {
	out := append([]Item(nil), items...)
	y, mo, d := f.Now.Date()
	for _, m := range f.Merged {
		if my, mm, md := m.MergedAt.In(f.Now.Location()).Date(); m.Number <= 0 || my != y || mm != mo || md != d {
			continue
		}
		pid, byRepo := m.ProjectID, false
		for _, q := range f.Projects {
			if pid == "" && q.Repo != "" && strings.EqualFold(q.Repo, m.Repo) {
				pid, byRepo = q.ID, true
			}
		}
		if pid != p.ID {
			continue
		}
		pr := PR{Repo: m.Repo, Number: m.Number, Title: m.Title, HeadRef: m.HeadRef, ProjectID: p.ID, Updated: m.MergedAt,
			Pull: &GHPull{Number: m.Number, MergedAt: m.MergedAt}}
		linked := false
		for i := range out {
			it := &out[i]
			if it.PR == nil && it.Branch != "" && it.Branch == m.HeadRef && strings.EqualFold(it.Repo, m.Repo) {
				prc := pr
				it.PR, it.Linked, linked = &prc, true, true
				if prc.Updated.After(it.LastMove) {
					it.LastMove = prc.Updated
				}
				break
			}
		}
		if !linked {
			prc := pr
			out = append(out, Item{ID: "pr\x00" + strings.ToLower(m.Repo) + "\x00" + strconv.Itoa(m.Number), ProjectID: p.ID, Repo: m.Repo,
				Branch: m.HeadRef, PR: &prc, LastMove: m.MergedAt, ByRepo: byRepo})
		}
	}
	return out
}

func tiedHead(it Item) string {
	on := map[string]bool{it.PR.Pull.HeadRefOid: true}
	for _, c := range it.PR.Pull.Commits {
		on[c.Oid] = true
	}
	head := ""
	for _, a := range it.Agents {
		if a.Head == "" || a.Branch == "" {
			continue
		}
		if !on[a.Head] {
			return a.Head
		}
		if head == "" {
			head = a.Head
		}
	}
	return head
}

func workOf(f Facts, it Item, known bool) Work {
	var w Work
	for _, a := range it.Agents {
		if a.State == StateNeedsYou {
			w.NeedsYou = true
		}
	}
	if !known || it.PR == nil {
		return w
	}
	if it.PR.Pull != nil {
		pull := *it.PR.Pull
		w.Pull = &pull
		if pull.MergedAt.IsZero() {
			w.GitHead = tiedHead(it)
		}
	} else {
		w.Pull = &GHPull{Number: it.PR.Number, IsDraft: it.PR.Draft}
	}
	for _, h := range f.Helpers {
		if h.ProjectID == it.ProjectID && hasInt(h.PRs, it.PR.Number) {
			w.Helpers = append(w.Helpers, Helper{Test: h.Test, Since: h.Since})
		}
	}
	for _, q := range f.Questions {
		if q.ProjectID == it.ProjectID && hasInt(q.PRs, it.PR.Number) {
			w.LeadAsks, w.LeadAsksAt = true, q.At
		}
	}
	return w
}

func checkNames(checks []GHCheck) []string {
	var bad, running, skipped []string
	for _, c := range checks {
		name := c.Name
		if name == "" {
			name = c.Context
		}
		switch r := checkResult(c); {
		case r == "SUCCESS":
		case r == "SKIPPED", r == "NEUTRAL":
			skipped = append(skipped, "skipped:"+name)
		case r == "FAILURE", r == "ERROR", r == "TIMED_OUT", r == "CANCELLED", r == "ACTION_REQUIRED", r == "STARTUP_FAILURE":
			bad = append(bad, "failed:"+name)
		default:
			running = append(running, "running:"+name)
		}
	}
	return append(append(bad, running...), skipped...)
}
