package agentops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/llm/opencodep"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is u on an agent branch: folding a child agent's work back into
// its parent.
//
// The idea in plain words: a child agent worked on its own copy of the code.
// Folding it is "bring the code home and tell the parent what happened". Arbor
// saves the child's last edits as a commit on the child's own branch, asks a
// throwaway copy of the child's conversation for a short summary (the child is
// never touched), and shows you everything in one pane: the summary, what
// changed, and whether the code would merge cleanly into the parent. Only on y
// does anything land. If it can't land cleanly, no code changes; instead Arbor
// offers to ask the parent agent to do the merge itself. Only after a merge
// that worked does the child get stopped and its folder and branch cleaned up.
//
// Every saved path and branch is checked again before any git write: a
// worktree must be <home>/worktrees/<project>/<slug> on the branch
// arbor/<slug>, and the merge target is either such a worktree (the parent's)
// or the project folder itself, nothing else. A worktree the agent's own
// program made for the branch counts as such a worktree (gitwork.CheckMade).

// FoldPrefix starts the line typed into the parent after a fold.
const foldPrefixFmt = "Folded from %s: "

// foldTimeout bounds each git step of a fold.
const foldTimeout = 2 * time.Minute

// foldSummaryPrompt asks the fork of the child for the summary.
const foldSummaryPrompt = "Your work in this branch is being folded back into the agent you were branched from. " +
	"Write a short note to that agent. " + summaryAsk

// foldGit is the part of gitwork a fold uses.
type foldGit interface {
	CommitAll(ctx context.Context, worktree, message string) (*gitwork.CommitResult, error)
	DiffStat(ctx context.Context, worktree, base string) ([]gitwork.FileStat, bool, error)
	MergeBase(ctx context.Context, worktree, base string) (string, error) // the fork point when none was saved
	DryMerge(ctx context.Context, repoDir, target, source string) (*gitwork.DryMergeResult, error)
	IgnoredFiles(ctx context.Context, worktree string) (*gitwork.IgnoredReport, error)
	MergeInto(ctx context.Context, targetDir, targetBranch, source, expected, message string) (string, error)
	RemoveWorktree(ctx context.Context, repoDir, worktree string, why gitwork.RemoveReason) error
	DeleteBranch(ctx context.Context, repoDir, branch, into, parent string) error
	Push(ctx context.Context, worktree, remote, branch string) error
	RemoteURL(ctx context.Context, repoDir, remote string) (string, error)                          // origin's push address (ship.go)
	PushTarget(ctx context.Context, worktree, remote, url string) error                             // a push goes only there
	PRCreateIn(ctx context.Context, worktree, repo, head, base, title, body string) (string, error) // repo, head and base named
	AddWorktree(ctx context.Context, repoDir, worktree, branch string) error                        // putting a paused agent's folder back (ship.go)
}

// foldPhase is where a fold is.
type foldPhase int

const (
	foldPreparing foldPhase = iota // committing and looking (git)
	foldSumming                    // the summary is being written
	foldReady                      // the pane waits for y, n, e (or p)
	foldWorking                    // a merge, a send, a push or the cleanup is running
	foldLooking                    // u: is the branch merged already? (read only)
	foldAsking                     // u's first question: fold, or (merged by hand) clean up
)

// foldPlan is what a fold works on, worked out (and checked) when u is pressed.
type foldPlan struct {
	ChildID, ChildName, ChildKey, Runtime string
	Worktree, Branch, Fork                string // the child's
	Session, Pane                         string // what Arbor recorded when it started the child
	PID                                   int
	RepoDir                               string // the project folder
	TargetDir, TargetBranch               string // where the merge lands
	TargetIsArbor                         bool   // the target is the parent's own arbor worktree
	ParentID, ParentKey, ParentName       string // "" when there is no parent agent
	Title                                 string // the child's node title (merge message, PR title)
	ClaudeTitle                           string // the title Claude Code gave its session, "" when none (PR title when Title is only the name)
	TopLevel                              bool   // no parent agent: base merge or PR
	ResumeID                              string // the session or thread id the program knows (pause saves it, resume uses it)
	// Flags are the owner's extra flags the child was started with
	// (tree.Node.AgentFlags): its Code Mode setting, when it has one, is the
	// one a headless copy of its session uses (codeModeOf).
	Flags string
	// InFolder marks w on an agent with no worktree of its own: Worktree is
	// the folder it works in (the project folder), there is no branch, and
	// nothing is committed (ship.go planFolder).
	InFolder bool
	// Project is the project whose tree holds ChildID: the pane's keys and
	// answers are handled there, whichever project is open (Host.Project).
	Project string
}

// foldFacts is what the preparing step found.
type foldFacts struct {
	// Looked marks the answer of u's first look (handMerged), before
	// anything is committed: HandMerged is all it carries.
	Looked     bool
	HandMerged bool
	NoOwn      bool   // with HandMerged: the branch never had commits of its own
	Commit     string // the child's branch tip after the commit
	Committed  bool   // a new commit was made
	Warnings   []string
	Stats      []gitwork.FileStat
	StatsCut   bool
	StatsErr   string
	Dry        *gitwork.DryMergeResult
	TargetOn   string // the branch the target folder is on
	Dirty      int    // changed or new files in the target folder
	Ignored    *gitwork.IgnoredReport
}

// agentFold is a fold in progress; nil when none is open.
type agentFold struct {
	Plan    foldPlan
	Phase   foldPhase
	Facts   *foldFacts
	Summary string
	Forked  bool   // the summary came from a fork of the child's session
	NoFork  string // why it did not, when it did not
	Tail    bool   // the summary was written from the end of the transcript
	Ask     bool   // y asks the parent to merge (the merge itself is not possible)
	Why     string // why a merge is not possible, "" when it is
	Cancel  context.CancelFunc
	Merged  string      // after a merge: the merge commit and the undo line
	Short   string      // after a merge: Merged without the folder, for the bottom line
	Untold  string      // after a merge: why the parent was not told, "" when it was or may yet be
	Done    string      // a ship that stopped part-way: what it did already (a commit, a push)
	Sending bool        // after a merge: the summary is on its way to the parent
	Told    bool        // after a merge: the summary reached the parent
	Mode    foldMode    // what the pane is for (ship.go); the zero value is a fold
	Finish  bool        // the pane finishes a fold the parent already merged (foldfinish.go)
	Restart *restartRun // :restart's plan and progress (restartall.go)
	Left    tracking.Left
	// Title is the child's node title, for the fold's commit message.
	Title string
	// HandMerged: the branch has nothing left to merge into its target
	// (handMerged), so u offers only the cleanup; NoOwn says it never had
	// commits of its own (else they were merged by hand).
	HandMerged bool
	NoOwn      bool
	// pause is a pause's commit and stop once its y started them
	// (ship.go pauseRun): FinishPause ends it on the way out.
	pause  *pauseJob
	answer *Answer
}

// The messages of a fold. Each carries the child's node id, so an answer for a
// fold that was closed meanwhile is dropped, and the project whose tree holds
// it (MsgProject), so the shell hands it to that project.
type (
	foldPreparedMsg struct {
		NodeID  string
		Project string
		Facts   *foldFacts
		Err     error
	}
	foldSummaryMsg struct {
		NodeID  string
		Project string
		Text    string
		Err     error
		// ForkErr is why the copy of the session failed, when the summary
		// (or Err) then came from the end of the transcript instead.
		ForkErr error
	}
	foldMergedMsg struct {
		NodeID  string
		Project string
		Commit  string
		Pre     string // the target branch's commit just before the merge ("" when unsure)
		Err     error
	}
	foldSentMsg struct {
		NodeID  string
		Project string
		Ask     bool // it was the ask-the-parent message
		Inner   tea.Msg
	}
	// foldNoticeMsg sets a fold's result line once more, after the Agents
	// view has taken the send's own result (which says "Replied to ..."):
	// the fold's result is what stays on the bottom line. An empty Text puts
	// back the line the fold's cleanup set (State.foldLine), if it set one.
	foldNoticeMsg struct {
		NodeID  string
		Project string
		Text    string
	}
	foldCleanedMsg struct {
		NodeID      string
		Project     string
		StopRefused bool   // the child could not be confirmed as Arbor's and is still running
		Stop        string // what happened to the child's tmux agent
		Left        []string
		Removed     bool // the worktree folder is gone
	}
	foldPRMsg struct {
		NodeID  string
		Project string
		Pushed  bool
		URL     string
		Err     error
	}
)

func (m *State) foldGit() (foldGit, error) {
	return gitwork.New(m.host.Workspace().Home())
}

// ---- checking the saved facts ----

var (
	arborBranchRe = regexp.MustCompile(`^arbor/([a-z0-9]([a-z0-9-]*[a-z0-9])?)$`)
	baseBranchRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
)

// realOrClean resolves symlinks where it can.
func realOrClean(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// checkOwnWorktree refuses a saved worktree path or branch that is not exactly
// one Arbor made for this project: <home>/worktrees/<project id>/<slug> on the
// branch arbor/<slug>. A saved file is never trusted.
// The one other folder it takes is a worktree the agent's program made for
// the branch, by gitwork's rule (gitwork.CheckMade).
func checkOwnWorktree(home, projectID, repoDir, path, branch string) error {
	if err := checkOwnWorktreePath(home, projectID, repoDir, path, branch); err != nil {
		return err
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return errors.New("the worktree folder is gone; not folding")
	}
	return nil
}

// checkOwnWorktreePath is checkOwnWorktree without the check that the folder
// exists (a paused agent's folder may have been removed by hand; resume puts
// it back).
func checkOwnWorktreePath(home, projectID, repoDir, path, branch string) error {
	m := arborBranchRe.FindStringSubmatch(branch)
	if m == nil {
		return fmt.Errorf("the saved branch %q is not an Arbor branch; not folding", common.CleanLine(branch, 60))
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("the saved worktree path is not a clean absolute path; not folding")
	}
	want := filepath.Join(realOrClean(home), "worktrees", projectID, m[1])
	if realOrClean(path) != want {
		if gitwork.InMadeRoot(path) {
			ctx, cancel := context.WithTimeout(context.Background(), foldTimeout)
			defer cancel()
			if err := gitwork.CheckMade(ctx, path, branch, repoDir); err != nil {
				return fmt.Errorf("the saved worktree %s can't be used for %s (%s); not folding", common.CleanLine(path, 200), branch, common.CleanLine(err.Error(), 300))
			}
			return nil
		}
		return fmt.Errorf("the saved worktree %s is not Arbor's folder for %s; not folding", common.CleanLine(path, 80), branch)
	}
	return nil
}

// agentName is how an agent node is named in the pane and messages.
func agentName(n *tree.Node) string {
	return common.CleanLine(firstNonEmpty(n.ClaudeName, n.Title), common.MaxTitleRunes)
}

// The notices for a project-folder parent that is not at rest.
const (
	parentBusyNotice    = "The parent is busy; fold when it stops"
	parentUnknownNotice = "The parent's state isn't known yet; try again in a moment"
)

// parentNotAtRest says why the parent agent of a fold into the project folder
// is not at rest, or "" when it is. At rest means idle (at its input prompt,
// waiting for your next message) or done. Anything else counts as mid-turn:
// working, or waiting at a permission prompt or question in the middle of a
// turn (needs-you), or a state not known yet (every agent right after a
// restart, before the first poll).
func (m *State) parentNotAtRest(p foldPlan) string {
	parent := m.host.Tree().Get(p.ParentID)
	if parent == nil {
		return "Arbor can't find the parent agent any more"
	}
	switch parent.ClaudeState {
	case "idle", "done":
		if row, ok := m.restartRowWith(parent.LiveKey); ok && row.Unread {
			return parentUnknownNotice
		}
		return ""
	case "":
		return parentUnknownNotice
	}
	return parentBusyNotice
}

// mergesUnderParent reports whether the merge lands in the folder a live
// parent agent works in (the project folder), which needs the busy guard.
func (p foldPlan) mergesUnderParent() bool { return p.ParentID != "" && !p.TargetIsArbor }

// planFold works out and checks what folding child means, or says why it
// can't be folded.
func (m *State) planFold(child *tree.Node) (foldPlan, string) { return m.planFoldOpts(child, false) }

// planFoldOpts is planFold; finishing is true when the code is merged already
// (foldfinish.go), so the busy-parent guard, which protects a merge, is skipped.
func (m *State) planFoldOpts(child *tree.Node, finishing bool) (foldPlan, string) {
	if why := foldKindRefusal(child); why != "" {
		return foldPlan{}, why
	}
	ws := m.host.Workspace()
	info, ok := child.BranchInfo()
	proj := m.host.Project()
	switch {
	case !ok || info.Worktree == "":
		return foldPlan{}, "Only an agent with its own worktree can be folded"
	case child.Status == tree.StatusFolded:
		return foldPlan{}, "This agent is already folded"
	case info.Paused:
		return foldPlan{}, "This agent is paused; resume it before folding"
	case tracking.IdentityUnknown(child): // u stops it: written while ps could not read its process, a poll reads it first
		return foldPlan{}, tracking.UnknownIdentityWords
	case proj.IsPersonal() || !filepath.IsAbs(proj.Path):
		return foldPlan{}, "Folding needs a project folder"
	}
	if err := checkOwnWorktree(ws.Home(), proj.ID, proj.Path, info.Worktree, info.Branch); err != nil {
		return foldPlan{}, err.Error()
	}
	p := foldPlan{
		ChildID: child.ID, ChildName: agentName(child), ChildKey: agentKey(child), Runtime: child.AgentRuntime,
		Title: common.CleanLine(child.Title, 70), ClaudeTitle: child.ClaudeTitle,
		Worktree: info.Worktree, Branch: info.Branch, Fork: info.Fork,
		Session: info.Session, Pane: info.Pane, PID: info.PID, RepoDir: proj.Path, Project: proj.ID,
		Flags: child.AgentFlags,
	}
	outsideParent, outsideDir := false, ""
	if info.Parent == "" {
		p.TopLevel = true
	} else {
		parent := m.host.Tree().Get(info.Parent)
		if parent == nil || parent.Type != tree.NodeAgent || parent.Status == tree.StatusFolded {
			return foldPlan{}, "Arbor can't find the agent this one was branched from, so it can't be folded into it"
		}
		p.ParentID, p.ParentKey, p.ParentName = parent.ID, agentKey(parent), agentName(parent)
		outsideParent = parent.Outside
		if outsideParent {
			// A parent Arbor did not start: the code lands in the folder it works in,
			// which may be one of the project's other worktrees (outside.go).
			outsideDir = workTreeRoot(parent.ClaudeCwd)
		}
		if pinfo, ok := parent.BranchInfo(); ok && pinfo.Worktree != "" { // an outside parent has no worktree: the code goes to the project folder
			if pinfo.Paused {
				return foldPlan{}, "The parent agent is paused; resume it before folding into it"
			}
			if err := checkOwnWorktree(ws.Home(), proj.ID, proj.Path, pinfo.Worktree, pinfo.Branch); err != nil {
				return foldPlan{}, "The parent's " + strings.TrimSuffix(err.Error(), "; not folding") + "; not folding"
			}
			p.TargetDir, p.TargetBranch, p.TargetIsArbor = pinfo.Worktree, pinfo.Branch, true
		}
	}
	if p.TargetDir == "" { // the project folder, on the base branch the child started from
		if !baseBranchRe.MatchString(info.Base) || strings.Contains(info.Base, "..") {
			return foldPlan{}, "The saved base branch is not usable; not folding"
		}
		p.TargetDir, p.TargetBranch = proj.Path, info.Base
		if outsideParent {
			if outsideDir == "" {
				return foldPlan{}, "Arbor doesn't know which folder the parent works in, so it can't fold into it"
			}
			p.TargetDir = outsideDir
		}
		// A parent agent working in the project folder: its files are the
		// merge target, so never merge under it while it is mid-turn.
		if p.mergesUnderParent() && !finishing {
			if why := m.parentNotAtRest(p); why != "" {
				return foldPlan{}, why
			}
		}
	}
	if strings.EqualFold(p.TargetBranch, p.Branch) {
		return foldPlan{}, "The branch can't be folded into itself"
	}
	return p, ""
}

// ---- u: commit, look, then the summary ----

// foldKindRefusal is why u can't fold or clean up an agent of this program
// at all (the record's own word, asked of the programs table's Fold), "" when
// it may. It comes before any question,
// and nothing on disk is touched.
func foldKindRefusal(n *tree.Node) string {
	if n == nil {
		return ""
	}
	return programs.ByRuntime(n.AgentRuntime).Rule(programs.Fold).Reason
}

// startAgentFold is u on an agent node with a worktree.
func (m *State) startAgentFold(child *tree.Node) tea.Cmd {
	if why := foldKindRefusal(child); why != "" {
		m.host.SetNotice(why)
		return nil
	}
	if m.fold != nil {
		m.host.SetNotice("A fold is already open")
		return nil
	}
	if m.refuseOutsideFold(child) {
		return nil
	}
	if child.MergedByParent && child.Status != tree.StatusFolded && finishable(child) {
		return m.startFinish(child) // the parent merged it: u now finishes (foldfinish.go)
	}
	plan, why := m.planFold(child)
	if why != "" {
		m.host.SetNotice(why)
		return nil
	}
	g, err := m.foldGit()
	if err != nil {
		m.host.SetNotice(err.Error())
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.fold = &agentFold{Plan: plan, Phase: foldLooking, Cancel: cancel, Title: child.Title}
	m.host.SetNotice("Looking at " + plan.ChildName + "'s branch... Esc cancels")
	return func() tea.Msg {
		return foldPreparedMsg{NodeID: plan.ChildID, Project: plan.Project, Facts: looked(handMerged(ctx, g, plan))}
	}
}

// handMerged reports whether the child's branch has nothing left to merge
// into the branch a fold would merge it into, with nothing uncommitted in
// its folder: then u offers only the cleanup. noOwn says the branch never had
// commits of its own (its head is where it started); otherwise its commits
// are already in the base (merged by hand). It only reads; any doubt is
// false.
func handMerged(ctx context.Context, g foldGit, p foldPlan) (merged, noOwn bool) {
	a, ok := g.(ancestorGit)
	if !ok {
		return false, false
	}
	ctx, cancel := context.WithTimeout(ctx, foldTimeout)
	defer cancel()
	tip, err := revParse(ctx, p.Worktree, "HEAD")
	if err != nil {
		return false, false
	}
	if changes, err := claudecode.Changes(ctx, p.Worktree, "HEAD"); err != nil || len(changes) > 0 {
		return false, false
	}
	parent := ""
	if p.TargetIsArbor {
		parent = p.TargetBranch
	}
	if in, err := a.IsAncestor(ctx, p.RepoDir, p.Branch, p.TargetBranch, parent); err != nil || !in {
		return false, false
	}
	// Where the branch started: the recorded fork point, else the oldest
	// entry of the branch's reflog (where git created it), else the base's
	// head (a head equal to its base has nothing of its own).
	start := ""
	switch {
	case p.Fork != "":
		start, _ = revParse(ctx, p.Worktree, p.Fork)
	default:
		start = branchCreatedAt(ctx, p.RepoDir, p.Branch)
		if start == "" {
			start, _ = revParse(ctx, p.RepoDir, "refs/heads/"+p.TargetBranch)
		}
	}
	return true, start != "" && tip == start
}

// looked is the answer of u's first look.
func looked(merged, noOwn bool) *foldFacts {
	return &foldFacts{Looked: true, HandMerged: merged, NoOwn: noOwn}
}

// foldBegin is y on u's first question: commit the child's changes, look at
// the merge and write the summary, as u did before it asked.
func (m *State) foldBegin() tea.Cmd {
	f := m.fold
	g, err := m.foldGit()
	if err != nil {
		m.host.SetNotice(err.Error())
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.Cancel, f.Phase = cancel, foldPreparing
	plan, title := f.Plan, f.Title
	m.host.SetNotice("Folding " + plan.ChildName + ": saving its changes...")
	return func() tea.Msg {
		facts, err := prepareFold(ctx, g, plan, title)
		return foldPreparedMsg{NodeID: plan.ChildID, Project: plan.Project, Facts: facts, Err: err}
	}
}

// foldCleanOnly is y on a branch merged by hand: nothing is merged, the
// child is stopped and its folder and branch removed, as after a fold.
func (m *State) foldCleanOnly() tea.Cmd {
	f := m.fold
	p := f.Plan
	f.Phase = foldWorking
	f.Summary = "Merged by hand into " + p.TargetBranch + "."
	f.Merged = p.Branch + " was already in " + p.TargetBranch + " (merged by hand)"
	m.host.SetNotice("Cleaning up " + p.ChildName + "...")
	if f.NoOwn {
		f.Summary = "No commits of its own; nothing was folded."
		f.Merged = p.Branch + " had no commits of its own (nothing merged)"
	}
	m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + ": " + f.Merged + "; cleaning up")
	return m.foldCleanup()
}

// foldAskQuestion is u's first question, before anything is written.
func (f *agentFold) foldAskQuestion() string {
	p := f.Plan
	if f.HandMerged && f.NoOwn {
		return p.ChildName + " has no commits of its own to fold. Clean up? y/n (stops the agent, removes its worktree and branch)"
	}
	if f.HandMerged {
		return p.ChildName + "'s branch is already in " + p.TargetBranch + " (merged by hand). Clean up? y/n (stops the agent, removes its worktree and branch)"
	}
	into := p.TargetBranch
	if !p.TopLevel {
		into = p.ParentName
	}
	return "Fold " + p.ChildName + " into " + into + "? y/n (commits its changes and writes a summary; the merge asks again)"
}

// prepareFold is step (1) and the looking of step (3): commit the child's
// changes on its branch, then the diff stat against the fork point, the state
// of the target folder, the dry merge and the ignored files. Only the commit
// writes anything, and only to the child's own branch.
func prepareFold(ctx context.Context, g foldGit, p foldPlan, title string) (*foldFacts, error) {
	ctx, cancel := context.WithTimeout(ctx, foldTimeout)
	defer cancel()
	on, err := claudecode.CurrentBranch(ctx, p.Worktree)
	if err != nil {
		return nil, err
	}
	if on != p.Branch {
		return nil, fmt.Errorf("the worktree is on %s, not the saved branch %s; not folding", common.CleanLine(on, 60), p.Branch)
	}
	c, err := g.CommitAll(ctx, p.Worktree, "arbor: fold "+common.CleanLine(title, 60))
	if err != nil {
		return nil, err
	}
	f := &foldFacts{Commit: c.Commit, Committed: c.Changed, Warnings: c.Warnings}
	forkStats(ctx, g, p, f)
	if f.TargetOn, err = claudecode.CurrentBranch(ctx, p.TargetDir); err != nil {
		f.TargetOn = ""
	}
	changes, err := claudecode.Changes(ctx, p.TargetDir, "HEAD")
	if err != nil {
		return nil, err
	}
	f.Dirty = len(changes)
	if f.Dry, err = g.DryMerge(ctx, p.RepoDir, "refs/heads/"+p.TargetBranch, p.Branch); err != nil {
		return nil, err
	}
	if f.Ignored, err = g.IgnoredFiles(ctx, p.Worktree); err != nil {
		return nil, err
	}
	return f, nil
}

// handleFoldPrepared shows what was found and starts the summary.
func (m *State) handleFoldPrepared(msg foldPreparedMsg) tea.Cmd {
	f := m.foldOf(msg.NodeID)
	if f == nil {
		return nil
	}
	if msg.Err != nil {
		m.closeFold()
		m.host.SetNotice("Not folded: " + f.Plan.ChildName + ": " + common.CleanLine(msg.Err.Error(), 200))
		return nil
	}
	if f.Phase == foldLooking { // u's look: now its question
		f.Phase, f.HandMerged = foldAsking, msg.Facts != nil && msg.Facts.HandMerged
		f.NoOwn = f.HandMerged && msg.Facts.NoOwn
		m.host.SetNotice(f.foldAskQuestion())
		return nil
	}
	f.Facts = msg.Facts
	if f.Finish { // finishing a fold the parent merged: the look is only the ignored files
		f.Phase = foldReady
		m.host.SetNotice(m.finishHint())
		return nil
	}
	if f.Mode == modeShip { // P: nothing to merge; only the summary is left (ship.go)
		return m.startFoldSummary()
	}
	f.Why = mergeProblem(f.Plan, f.Facts)
	f.Ask = f.Why != "" && !f.Plan.TopLevel
	if msg.Facts.Committed {
		m.host.LogEvent("Agent " + common.Quoted(f.Plan.ChildName) + ": changes committed on " + f.Plan.Branch + " for a fold")
	}
	return m.startFoldSummary()
}

// codeModeOf is the Code Mode value an agent was started with, from the
// environment settings in its extra flags, "" when it set none. An empty value
// is Code Mode off, given as "0" so the copy does not fall back on the
// owner's setting.
func codeModeOf(flags string) string {
	v, ok := tmuxdesk.EnvValue(flags, tmuxdesk.CodeModeVar)
	switch {
	case !ok:
		return ""
	case v == "":
		return "0"
	}
	return v
}

// mergeProblem says why the merge can't be done now, "" when it can.
func mergeProblem(p foldPlan, f *foldFacts) string {
	where := "the project folder"
	if p.TargetIsArbor {
		where = p.ParentName + "'s worktree"
	}
	switch {
	case f.TargetOn != p.TargetBranch:
		on := f.TargetOn
		if on == "" {
			on = "no branch"
		}
		return where + " is on " + common.CleanLine(on, 40) + ", not " + p.TargetBranch
	case f.Dirty > 0:
		return fmt.Sprintf("%s has uncommitted changes (%d files)", where, f.Dirty)
	case f.Dry == nil || !f.Dry.Clean:
		return "the merge would conflict"
	}
	return ""
}

// startFoldSummary is step (2): the Fold role's summary from a headless fork of
// the child's session (the child itself is never resumed or written to). When
// no fork is possible it falls back to the end of the child's transcript.
func (m *State) startFoldSummary() tea.Cmd {
	f := m.fold
	src := m.host.SideSource(f.Plan.ChildKey, maxSideTail)
	agentModel := ""
	if programs.ByRuntime(f.Plan.Runtime).IsOpenCode() {
		src.Fork, agentModel = m.openCodeSession(f.Plan.ChildID)
	}
	p, fork, why, err := m.foldSummaryProvider(f.Plan.Runtime, src, agentModel)
	f.NoFork = why
	if err != nil {
		return m.foldNoSummary(err.Error(), "Not folded: "+f.Plan.ChildName+": "+err.Error())
	}
	req := llm.Request{
		System:   "You are a coding agent's branch, about to be folded back into the agent it was branched from. Answer in plain text.",
		ChildEnv: true,
		CodeMode: codeModeOf(f.Plan.Flags),
	}
	prompt := foldSummaryPrompt
	if f.Mode == modeShip {
		prompt, req.System = shipSummaryPrompt, "You are a coding agent's branch, about to be pushed with a pull request. Answer in plain text."
	}
	req.Conversation = llm.FromHistory([]llm.Turn{{Role: string(llm.RoleUser), Text: prompt}})
	// The transcript request is the fallback for a fork that fails (Claude
	// Code will not resume a session started in Code Mode outside its own
	// terminal, for one): the same question, answered from the end of the
	// transcript, which needs no resume.
	var tail *tailSummary
	switch {
	case fork:
		if src.Tail != "" {
			tail = m.tailFallback(req, src.Tail)
		}
		req.ForkFrom = src.Fork
		if programs.ByRuntime(f.Plan.Runtime).IsCodex() {
			req.Dir = f.Plan.Worktree // codex exec -C, so the fork's thread is not recorded under Arbor's folder
		}
		if programs.ByRuntime(f.Plan.Runtime).IsOpenCode() {
			req.Dir = f.Plan.Worktree
		}
	case src.Tail != "":
		withTail(&req, src.Tail)
	default:
		why := "Arbor can't find the agent's session or transcript to summarize"
		if src.Why != "" {
			why = src.Why
		}
		if k := programs.ByRuntime(f.Plan.Runtime); !k.Has(programs.PullRequestSummary) {
			why = k.Lacks(programs.PullRequestSummary)
		}
		return m.foldNoSummary(why, "Not folded: "+f.Plan.ChildName+": "+why)
	}
	f.Phase, f.Forked, f.Tail = foldSumming, fork, !fork
	if f.Mode == modeShip {
		m.host.SetNotice("Shipping " + f.Plan.ChildName + ": writing the pull request description...")
	} else {
		m.host.SetNotice("Folding " + f.Plan.ChildName + ": writing the summary...")
	}
	id, project := f.Plan.ChildID, f.Plan.Project
	ctx, cancel := context.WithCancel(context.Background())
	prev := f.Cancel
	f.Cancel = func() { cancel(); prev() }
	openCode := programs.ByRuntime(f.Plan.Runtime).IsOpenCode()
	return func() tea.Msg {
		text, err := collect(ctx, p, req)
		if err == nil || !fork || ctx.Err() != nil || openCode {
			return foldSummaryMsg{NodeID: id, Project: project, Text: text, Err: err}
		}
		forkErr := err
		if tail == nil {
			return foldSummaryMsg{NodeID: id, Project: project, Err: errors.New("Arbor can't find the agent's transcript to summarize instead"), ForkErr: forkErr}
		}
		if tail.err != nil {
			return foldSummaryMsg{NodeID: id, Project: project, Err: fmt.Errorf("the transcript summary can't run (%w)", tail.err), ForkErr: forkErr}
		}
		text, err = collect(ctx, tail.p, tail.req)
		return foldSummaryMsg{NodeID: id, Project: project, Text: text, Err: err, ForkErr: forkErr}
	}
}

// tailSummary is the fallback summary request and its provider (or why
// there is none).
type tailSummary struct {
	p   llm.Provider
	req llm.Request
	err error
}

// tailFallback builds the transcript summary that stands in for a failed
// fork. It uses the same provider a fold without a session would use.
func (m *State) tailFallback(req llm.Request, tail string) *tailSummary {
	withTail(&req, tail)
	p, err := m.foldProvider(func() (llm.Provider, error) { return m.ProviderFor(m.host.SummaryModel()) })
	return &tailSummary{p: p, req: req, err: err}
}

// withTail makes req a one-shot that works from the end of the transcript
// instead of a copy of the session.
func withTail(req *llm.Request, tail string) {
	req.OneShot, req.ForkFrom, req.Dir = true, "", ""
	req.System += "\n\nWhat you know of your session is the end of its transcript:\n<transcript_end>\n" + clipTail(tail, maxSideTail) + "\n</transcript_end>"
}

// collect reads a whole reply.
func collect(ctx context.Context, p llm.Provider, req llm.Request) (string, error) {
	var b strings.Builder
	for ev := range p.Stream(ctx, req) {
		switch ev.Kind {
		case llm.EventText:
			b.WriteString(ev.Text)
		case llm.EventError:
			return "", ev.Err
		case llm.EventDone:
			if ev.StopReason != "" && ev.StopReason != llm.StopFinished {
				return "", fmt.Errorf("the summary stopped early (%s)", ev.RawStopReason)
			}
			return b.String(), nil
		default:
			// thinking, usage and tool events say nothing for the summary
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return "", errors.New("the summary ended unexpectedly")
}

// foldSummaryProvider is the provider for the summary: the program the child
// runs on (Claude Code, Codex or OpenCode), with the Fold role's model when the role is
// on that program, so it can fork the child's session; fork is true then.
// Without a session to fork, or when that program can't run, it is the Fold
// role's (or the current) provider working from the transcript's end.
func (m *State) foldSummaryProvider(runtime string, src SideSource, agentModel string) (p llm.Provider, fork bool, why string, err error) {
	want := keys.ClaudeCode
	k := programs.ByRuntime(runtime)
	switch {
	case k.IsCodex():
		want = keys.Codex
	case k.IsOpenCode():
		want = programs.IDOpenCode
	}
	switch why = m.host.BackendNotReady(want); {
	case !k.Has(programs.PullRequestSummary):
		why = k.Lacks(programs.PullRequestSummary) // never forked as Claude's (an Antigravity agent reaches here by P; planOwn refuses the other programs first)
	case src.Fork == "":
		why = "no session of it was found to copy"
	case why != "":
		why = common.BackendName(want) + " can't run (" + why + ")"
	default:
		model, effort := m.host.ProviderModel(want), m.host.ProviderEffort(want)
		if want == keys.ClaudeCode {
			if small := m.host.SummaryModel(); small != "" { // a summary needs no big model
				model = small
			}
		}
		if k.IsOpenCode() {
			model, effort = agentModel, ""
		}
		if role, ok := m.foldRole(); ok && role.Backend == want {
			model, effort = firstNonEmpty(role.Model, model), firstNonEmpty(role.Effort, effort)
		}
		p, err := m.buildProvider(want, model, effort)
		if err == nil {
			return p, true, "", nil
		}
		why = err.Error()
	}
	p, err = m.foldProvider(func() (llm.Provider, error) { return m.ProviderFor(m.host.SummaryModel()) })
	return p, false, why, err
}

func (m *State) openCodeSession(id string) (session, model string) {
	n := m.host.Tree().Get(id)
	if n == nil {
		return "", ""
	}
	session, why := m.conversationOf(n)
	if why != "" {
		session = ""
	}
	return session, n.AgentModel
}

// foldRole is the Fold role when there is a usable headless one.
func (m *State) foldRole() (workspace.Role, bool) {
	roles, _, err := m.host.Workspace().LoadRoles()
	if err != nil {
		return workspace.Role{}, false
	}
	role, ok := workspace.FindRole(roles, roleFoldName)
	return role, ok && role.Kind == workspace.RoleHeadless
}

// handleFoldSummary takes the finished summary and opens the question.
func (m *State) handleFoldSummary(msg foldSummaryMsg) {
	f := m.foldOf(msg.NodeID)
	if f == nil || f.Phase != foldSumming {
		return
	}
	if msg.ForkErr != nil { // the copy of the session failed; the transcript was tried
		f.Forked, f.Tail = false, true
		f.NoFork = forkFailReason(msg.ForkErr)
		m.host.LogEvent("Agent " + common.Quoted(f.Plan.ChildName) + ": copying its session for the summary failed: " + common.CleanLine(msg.ForkErr.Error(), 300))
	}
	text := capSummary(msg.Text)
	if msg.Err != nil || text == "" {
		why := "the model returned no summary"
		if msg.Err != nil {
			m.host.LogEvent("Agent " + common.Quoted(f.Plan.ChildName) + ": the summary failed: " + common.CleanLine(msg.Err.Error(), 300))
			why = summaryFailReason(msg.Err)
		}
		if msg.ForkErr != nil {
			why = f.NoFork + "; then from the transcript: " + why
		}
		m.foldNoSummary(why, "Fold of "+f.Plan.ChildName+" failed: "+why+". Nothing was merged")
		return
	}
	f.Summary, f.Phase = text, foldReady
	m.host.SetNotice(m.foldKeysHint())
}

// ---- the confirm pane ----

// AgentFoldOpen reports whether an agent fold's pane is open.
func (m *State) AgentFoldOpen() bool { return m.fold != nil }

// foldKeysHint is the status-bar line for the open pane.
func (m *State) foldKeysHint() string {
	f := m.fold
	switch {
	case f == nil:
		return ""
	case f.Finish:
		return m.finishHint()
	case f.Mode == modeRestartAll:
		return m.restartHint()
	case f.Mode != modeFold:
		return m.shipHint()
	case f.Phase == foldLooking:
		return "Looking at " + f.Plan.ChildName + "'s branch... Esc cancels"
	case f.Phase == foldAsking:
		return f.foldAskQuestion()
	case f.Phase != foldReady:
		return "Folding " + f.Plan.ChildName + "... Esc cancels"
	case f.Plan.TopLevel && f.Why == "":
		return f.Plan.mergeShort() + " y/n (in " + homeShort(f.Plan.TargetDir) + "; p opens a pull request instead, e edits)"
	case f.Plan.TopLevel:
		return "Open a pull request instead? p yes, n cancels (can't merge: " + f.Why + "; e edits)"
	case f.Ask:
		return "Ask " + f.Plan.ParentName + " to merge " + f.Plan.Branch + "? y/n (can't merge directly: " + f.Why + "; e edits)"
	case f.Why != "":
		return "Can't merge now (" + f.Why + "); n closes the fold"
	}
	return f.Plan.mergeShort() + " y/n (in " + homeShort(f.Plan.TargetDir) + ", then " + f.Plan.ParentName + " is told; e edits)"
}

// mergeShort is the start of that question for the status bar: the verb, the
// branch and where it lands. The folder follows the y/n there, so the question
// is whole on the first line.
func (p foldPlan) mergeShort() string {
	return "Merge " + p.Branch + " into " + p.TargetBranch + "?"
}

// mergeQuestion is the y/n question of a merge. It names the branch, the
// branch it lands on and the folder that is changed.
func (p foldPlan) mergeQuestion() string {
	return "Merge " + p.Branch + " into " + p.TargetBranch + " in " + homeShort(p.TargetDir) + "?"
}

// targetLabel names where the merge lands.
func (p foldPlan) targetLabel() string {
	if p.TargetIsArbor {
		return p.TargetBranch + " (" + p.ParentName + "'s worktree)"
	}
	if p.TargetDir != "" && p.TargetDir != p.RepoDir {
		return p.TargetBranch + " in " + homeShort(p.TargetDir) + " (" + p.ParentName + "'s folder)"
	}
	return p.TargetBranch + " in the project folder"
}

// workTreeRoot is the top of the git work tree dir is in (the folder holding
// ".git", a folder or, for a linked worktree, a file), "" when there is none.
// It only looks at the disk.
func workTreeRoot(dir string) string {
	for cur := filepath.Clean(dir); filepath.IsAbs(cur); cur = filepath.Dir(cur) {
		if _, err := os.Lstat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		if cur == filepath.Dir(cur) {
			break
		}
	}
	return ""
}

// AgentFoldView draws the pane.
func (m *State) AgentFoldView() string {
	f := m.fold
	if f == nil {
		return ""
	}
	if f.Finish {
		return m.finishView()
	}
	if f.Mode == modeRestartAll {
		return m.restartView()
	}
	if f.Mode != modeFold {
		return m.shipView()
	}
	p := f.Plan
	var b strings.Builder
	into := "the project's " + p.TargetBranch
	if !p.TopLevel {
		into = p.ParentName
	}
	b.WriteString("Fold " + p.ChildName + " into " + into + "\n\n")
	switch {
	case f.Phase == foldLooking:
		b.WriteString("Looking at its branch...\n")
		return b.String()
	case f.Phase == foldAsking && f.HandMerged:
		if f.NoOwn {
			b.WriteString(p.Branch + " has no commits of its own, and its folder has nothing uncommitted. There is nothing to fold into " + p.targetLabel() + ".\n\n")
		} else {
			b.WriteString(p.Branch + " is already part of " + p.targetLabel() + ": it was merged by hand, and its folder has nothing uncommitted. There is nothing left to merge.\n\n")
		}
		b.WriteString("y stops " + p.ChildName + " and removes its worktree and branch\n")
		b.WriteString("n cancels (nothing changes)")
		return b.String()
	case f.Phase == foldAsking:
		b.WriteString("y commits its uncommitted changes on " + p.Branch + ", writes a summary of its work and looks at the merge into " + p.targetLabel() + ". Nothing is merged until you answer the next question.\n\n")
		b.WriteString("n cancels (nothing changes)")
		return b.String()
	case f.Facts == nil && f.HandMerged:
		b.WriteString("Cleaning up...\n")
		return b.String()
	}
	if f.Facts == nil {
		b.WriteString("Saving its changes and looking at the merge...\n")
		return b.String()
	}
	fa := f.Facts
	if f.Why != "" { // the reason comes first: it decides what y does
		b.WriteString("Can't merge now: " + f.Why + ".\n\n")
	}
	short := fa.Commit
	if len(short) > 10 {
		short = short[:10]
	}
	if fa.Committed {
		b.WriteString("Its uncommitted changes were committed on " + p.Branch + " (" + short + ").\n")
	} else {
		b.WriteString("Nothing was uncommitted; " + p.Branch + " is at " + short + ".\n")
	}
	for _, w := range fa.Warnings {
		b.WriteString("Note: " + common.CleanLine(w, 120) + "\n")
	}
	b.WriteString("\nSummary")
	switch {
	case f.Phase == foldPreparing || f.Phase == foldSumming:
		b.WriteString(":\n(being written...)\n")
	default:
		if f.Forked {
			b.WriteString(" (from a copy of its session; e edits)")
		} else {
			b.WriteString(" (from the end of its transcript, since " + common.CleanLine(f.NoFork, 200) + "; e edits)")
		}
		b.WriteString(":\n" + f.Summary + "\n")
	}
	b.WriteString("\n" + statLines(fa))
	if fa.Dry != nil && fa.Dry.Clean {
		b.WriteString("Dry merge into " + p.targetLabel() + ": clean\n")
	} else if fa.Dry != nil {
		b.WriteString("Dry merge into " + p.targetLabel() + ": would conflict in " + listSome(fa.Dry.Conflicts, 6) + "\n")
	}
	if fa.Ignored != nil && fa.Ignored.Total > 0 {
		b.WriteString("Removing its worktree after the merge deletes these ignored files: " + listSome(fa.Ignored.Entries, 8))
		if fa.Ignored.Total > len(fa.Ignored.Entries) {
			fmt.Fprintf(&b, " (%d in all)", fa.Ignored.Total)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	if f.Phase != foldReady {
		b.WriteString("Working...\n")
		return b.String()
	}
	prefix := strings.TrimSpace(fmt.Sprintf(foldPrefixFmt, p.ChildName))
	switch {
	case p.TopLevel && f.Why == "":
		b.WriteString(p.mergeQuestion() + " y/n\n")
		b.WriteString("y merges, then stops the agent and removes its worktree and branch\n")
		b.WriteString("p pushes " + p.Branch + " and opens a pull request instead\n")
	case p.TopLevel:
		b.WriteString("p pushes " + p.Branch + " and opens a pull request (nothing is merged here)\n")
	case f.Ask:
		b.WriteString("y changes no code. Because " + f.Why + ", it types the summary into " + p.ParentName + " (starting \"" + prefix + "\") and asks it to merge " + p.Branch + " itself. When that merge lands, " + p.ChildName + " shows \"merged by parent\" and u finishes it\n")
	default:
		b.WriteString(p.mergeQuestion() + " y/n\n")
		b.WriteString("y merges, tells " + p.ParentName + " (starting \"" + prefix + "\"), then stops the child and removes its worktree and branch\n")
	}
	b.WriteString("n cancels (nothing more changes)   e edits the summary")
	return b.String()
}

// statLines is the diff stat against the fork point.
func statLines(fa *foldFacts) string {
	if fa.StatsErr != "" {
		return "Changes since the fork point: unknown (" + common.CleanLine(fa.StatsErr, 80) + ")\n"
	}
	add, del := 0, 0
	for _, s := range fa.Stats {
		add, del = add+s.Added, del+s.Deleted
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Changes since the fork point: %d files, +%d -%d\n", len(fa.Stats), add, del)
	for i, s := range fa.Stats {
		if i == 8 {
			fmt.Fprintf(&b, "  and %d more\n", len(fa.Stats)-8)
			break
		}
		fmt.Fprintf(&b, "  %s +%d -%d\n", common.CleanLine(s.Path, 60), s.Added, s.Deleted)
	}
	if fa.StatsCut {
		b.WriteString("  (list cut)\n")
	}
	return b.String()
}

// listSome joins up to n names.
func listSome(names []string, n int) string {
	if len(names) == 0 {
		return "(none named)"
	}
	more := ""
	if len(names) > n {
		more = fmt.Sprintf(" and %d more", len(names)-n)
		names = names[:n]
	}
	clean := make([]string, len(names))
	for i, s := range names {
		clean[i] = common.CleanLine(s, 60)
	}
	return strings.Join(clean, ", ") + more
}

// foldOf is the open pane when it is about the agent node id of the project
// the engine works on now (Host.Project), nil otherwise: node ids repeat
// across projects, so an answer is only taken by the pane of its own project.
func (m *State) foldOf(id string) *agentFold {
	if f := m.fold; f != nil && f.Plan.ChildID == id && f.Plan.Project == m.host.Project().ID {
		return f
	}
	return nil
}

// closeFold closes the pane and stops anything still running for it.
func (m *State) closeFold() {
	if m.fold != nil && m.fold.Cancel != nil {
		m.fold.Cancel()
	}
	m.fold = nil
}

// AgentFoldKey takes a key while the pane is open.
func (m *State) AgentFoldKey(msg tea.KeyMsg) tea.Cmd {
	f := m.fold
	key := msg.String()
	if f.Finish {
		return m.finishKey(key)
	}
	if f.Mode == modeRestartAll {
		return m.restartKey(msg)
	}
	if f.Mode != modeFold {
		return m.shipKey(msg)
	}
	if f.Phase == foldWorking {
		m.host.SetNotice("Still working on the fold")
		return nil
	}
	if key == "n" || key == "esc" {
		name := f.Plan.ChildName
		m.closeFold()
		m.host.SetNotice("Not folded; nothing was merged and " + name + " keeps running")
		return nil
	}
	if key == "y" || key == "p" {
		// The tree is the file as saved now: the app takes the project's lock
		// and takes in what another window saved before every key (app
		// updateOpen: lockOpen, refreshTree; keysIn for another project's
		// question). So a record another window rewrote meanwhile to a program
		// u may not work on is refused here, before anything is merged or removed.
		if why := foldKindRefusal(m.host.Tree().Get(f.Plan.ChildID)); why != "" {
			m.closeFold()
			m.host.SetNotice(why)
			return nil
		}
	}
	if f.Phase == foldAsking && key == "y" {
		if f.HandMerged {
			return m.foldCleanOnly()
		}
		return m.foldBegin()
	}
	if f.Phase != foldReady {
		return nil
	}
	switch key {
	case "e":
		id, project := f.Plan.ChildID, f.Plan.Project
		return m.host.EditText(f.Summary, func(text string, err error) tea.Msg {
			return SummaryEditedMsg{NodeID: id, Project: project, Text: text, Err: err}
		})
	case "y":
		switch {
		case f.Why == "":
			return m.foldMerge()
		case f.Ask:
			return m.foldAsk()
		}
		if f.Plan.TopLevel {
			m.host.SetNotice("Can't merge: " + f.Why + ". p opens a pull request, n cancels")
		} else {
			m.host.SetNotice("Can't merge: " + f.Why + ". n cancels")
		}
	case "p":
		if f.Plan.TopLevel {
			return m.foldPR()
		}
	}
	return nil
}

// ---- y: merge, tell the parent, clean up ----

// foldMerge merges the exact commit shown in the pane (MergeInto refuses if the
// branch moved), after checking once more that the target folder is still on
// the branch the pane named.
func (m *State) foldMerge() tea.Cmd {
	f := m.fold
	g, err := m.foldGit()
	if err != nil {
		m.host.SetNotice(err.Error())
		return nil
	}
	p, commit := f.Plan, f.Facts.Commit
	// Checked again here, not only when the pane opened: the parent may have
	// started a turn while the pane was up.
	if p.mergesUnderParent() {
		if why := m.parentNotAtRest(p); why != "" {
			m.host.SetNotice(why + "; nothing was merged")
			return nil
		}
	}
	f.Phase = foldWorking
	message := p.commitMessage(f.Summary)
	m.host.SetNotice("Merging " + p.Branch + "...")
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), foldTimeout)
		defer cancel()
		if on, err := claudecode.CurrentBranch(ctx, p.TargetDir); err != nil || on != p.TargetBranch {
			return foldMergedMsg{NodeID: p.ChildID, Project: p.Project, Err: errors.New("the target folder is no longer on " + p.TargetBranch + "; nothing was merged")}
		}
		pre, _ := revParse(ctx, p.TargetDir, "refs/heads/"+p.TargetBranch)
		c, err := g.MergeInto(ctx, p.TargetDir, p.TargetBranch, p.Branch, commit, message)
		if err == nil && pre != "" {
			// The undo line names the commit the branch was on just before; it
			// must be the merge's own first parent, or it is left out.
			if first, ferr := revParse(ctx, p.TargetDir, c+"^1"); ferr != nil || first != pre {
				pre = ""
			}
		}
		return foldMergedMsg{NodeID: p.ChildID, Project: p.Project, Commit: c, Pre: pre, Err: err}
	}
}

// handleFoldMerged takes the merge's result. A refusal changes nothing: a dirty
// target or a conflict turns the pane into the ask-the-parent offer.
func (m *State) handleFoldMerged(msg foldMergedMsg) tea.Cmd {
	f := m.foldOf(msg.NodeID)
	if f == nil {
		return nil
	}
	if f.Finish {
		m.handleFinishRefused(msg)
		return nil
	}
	p := f.Plan
	if msg.Err != nil {
		f.Phase = foldReady
		f.Why = common.CleanLine(msg.Err.Error(), 160)
		f.Ask = !p.TopLevel && (errors.Is(msg.Err, gitwork.ErrDirty) || errors.Is(msg.Err, gitwork.ErrConflict))
		if errors.Is(msg.Err, gitwork.ErrBranchMoved) || errors.Is(msg.Err, gitwork.ErrTargetMoved) {
			// The pane shows a state that is out of date (the child's branch or
			// the target changed), so close it and let the user look again.
			m.closeFold()
			m.host.SetNotice("Not folded: " + p.ChildName + ": " + msg.Err.Error() + ". Press u again to see the new state")
			return nil
		}
		m.host.SetNotice("Nothing was merged: " + f.Why + ". " + m.foldKeysHint())
		return nil
	}
	f.Merged = "merged as " + shortID(msg.Commit) + " into " + p.TargetBranch + " in " + homeShort(p.TargetDir)
	f.Short = "merged as " + shortID(msg.Commit) + " into " + p.TargetBranch
	if msg.Pre != "" {
		f.Merged += " (undo: git reset --merge " + msg.Pre + ")"
		f.Short += " (undo: git reset --merge " + msg.Pre + ")"
	}
	m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + " folded: " + p.Branch + " " + f.Merged)
	var cmds []tea.Cmd
	if p.ParentKey != "" {
		text := f.Summary + " Its code is now merged into your branch (" + p.TargetBranch + ")."
		if files := statPaths(f.Facts); len(files) > 0 {
			text += " Files changed under you: " + listSome(files, 12) + "."
		}
		if cmd, ok := m.host.SendToAgent(p.ParentKey, fmt.Sprintf(foldPrefixFmt, p.ChildName), text); ok {
			id, project := p.ChildID, p.Project
			f.Sending = true
			cmds = append(cmds, func() tea.Msg { return foldSentMsg{NodeID: id, Project: project, Inner: cmd()} })
		} else {
			m.host.LogEvent("Fold of " + common.Quoted(p.ChildName) + ": the summary could not be typed into " + common.Quoted(p.ParentName))
			f.Untold = "the summary could not be typed into it"
		}
	}
	cmds = append(cmds, m.foldCleanup())
	return tea.Batch(cmds...)
}

// foldCleanup runs after a merge that worked, and only then: stop the child's
// tmux agent (only the one Arbor started and recorded), remove its worktree
// and delete its merged branch. When the agent can't be confirmed as the one
// Arbor started, nothing is stopped and the folder and branch stay too (the
// agent may still be working in them).
func (m *State) foldCleanup() tea.Cmd {
	f := m.fold
	g, err := m.foldGit()
	if err != nil {
		id, project := f.Plan.ChildID, f.Plan.Project
		return func() tea.Msg { return foldCleanedMsg{NodeID: id, Project: project, Left: []string{err.Error()}} }
	}
	p, host := f.Plan, m.host
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), foldTimeout)
		defer cancel()
		return cleanupFolder(ctx, g, host, p)
	}
}

// cleanupFolder is the cleanup after code is merged, for a fold and for
// finishing a fold the parent merged: the recorded-identity stop, the folder
// kept while any pane is in it, the folder removed (git refuses uncommitted
// files), the branch deleted only once merged. Each refusal stops the later
// steps and is named in Left.
func cleanupFolder(ctx context.Context, g foldGit, host Host, p foldPlan) foldCleanedMsg {
	out := foldCleanedMsg{NodeID: p.ChildID, Project: p.Project}
	stop, err := host.StopStartedAgent(ctx, p.Session, p.Pane, p.PID)
	if err != nil {
		out.StopRefused = true
		out.Stop = "is still running (not stopped: " + common.CleanLine(err.Error(), 120) + ")"
		out.Left = append(out.Left, "the folder "+p.Worktree, "the branch "+p.Branch)
		return out
	}
	out.Stop = stop
	// Something else still working in the folder (a shell, another agent)
	// keeps it, and the branch with it.
	panes, err := host.PanesInFolder(ctx, p.Worktree, p.Pane)
	if err != nil || len(panes) > 0 {
		why := "tmux could not say what is in it"
		if err == nil {
			why = "tmux pane " + listSome(panes, 4) + " is still in it"
		}
		out.Left = append(out.Left, "the folder "+p.Worktree+" ("+why+")", "the branch "+p.Branch)
		return out
	}
	if err := g.RemoveWorktree(ctx, p.RepoDir, p.Worktree, gitwork.RemoveAfterFold); err != nil {
		out.Left = append(out.Left, "the folder "+p.Worktree+" ("+common.CleanLine(err.Error(), 100)+")", "the branch "+p.Branch)
		return out
	}
	out.Removed = true
	parent := ""
	if p.TargetIsArbor {
		parent = p.TargetBranch
	}
	if err := g.DeleteBranch(ctx, p.RepoDir, p.Branch, p.TargetBranch, parent); err != nil {
		out.Left = append(out.Left, "the branch "+p.Branch+" ("+common.CleanLine(err.Error(), 100)+")")
	}
	return out
}

// handleFoldCleaned marks the child folded (its code is merged whatever the
// cleanup managed) and closes the pane.
func (m *State) handleFoldCleaned(msg foldCleanedMsg) {
	f := m.foldOf(msg.NodeID)
	if f == nil {
		return
	}
	p := f.Plan
	m.fold = nil
	t := m.host.Tree()
	if msg.StopRefused {
		// The code is merged, but the child still runs in its folder on its
		// branch: it stays a live agent, marked "merged, still running".
		if n := t.Get(p.ChildID); n != nil {
			n.MergedNote = f.Summary
		}
		m.host.Persist()
		m.host.LogEvent("Fold of " + common.Quoted(p.ChildName) + ": " + f.Merged + "; the agent " + msg.Stop)
		m.foldResult(f, ". The agent "+msg.Stop+"; its folder and branch stay")
		return
	}
	if err := t.FoldAgent(p.ChildID, f.Summary); err != nil {
		m.host.SetNotice(err.Error())
	}
	if n := t.Get(p.ChildID); n != nil {
		n.EndedByYou = true // you ended it: never offered back after a restart (restore.go)
	}
	if !msg.Removed {
		if n := t.Get(p.ChildID); n != nil {
			n.WorktreePath = p.Worktree // the folder is still there; keep it on record
		}
	}
	m.host.Persist()
	m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + " " + msg.Stop)
	tail := "; the agent " + msg.Stop
	if len(msg.Left) > 0 {
		tail += ". Left in place: " + strings.Join(msg.Left, ", ")
		m.host.LogEvent("Fold of " + common.Quoted(p.ChildName) + " left " + strings.Join(msg.Left, ", "))
	}
	m.foldResult(f, tail)
}

// foldOutcome is a fold's result line in two parts, with the room between
// them for what became of the summary sent to the parent.
type foldOutcome struct {
	NodeID, Project, Parent, Head, Tail string
}

// line is the result line with the parent's part: told, not told and why,
// or (told == false, why == "") nothing.
func (o foldOutcome) line(told bool, why string) string {
	switch {
	case why != "":
		return o.Head + ", but " + o.Parent + " was not told (" + why + ")" + o.Tail
	case told:
		return o.Head + "; " + o.Parent + " was told" + o.Tail
	}
	return o.Head + o.Tail
}

// foldResult sets the result line of a fold that merged. When the summary
// is still on its way to the parent, the line is kept, and the send's result
// completes it (handleFoldSent).
func (m *State) foldResult(f *agentFold, tail string) {
	p := f.Plan
	o := foldOutcome{NodeID: p.ChildID, Project: p.Project, Parent: p.ParentName, Head: "Folded " + p.ChildName + ": " + f.shortMerged(), Tail: tail}
	m.foldTold = nil
	if f.Sending {
		m.foldTold = &o
	}
	m.setFoldLine(p.ChildID, o.line(f.Told, f.Untold))
}

// setFoldLine sets a fold's result line and remembers it, so a foldNoticeMsg
// can put it back.
func (m *State) setFoldLine(nodeID, text string) {
	m.foldLine = foldLine{NodeID: nodeID, Text: text}
	m.host.SetNotice(text)
}

// foldLine is the last fold result line, by the folded child's node id.
type foldLine struct{ NodeID, Text string }

// handleFoldNotice sets a fold's result line again (foldNoticeMsg).
func (m *State) handleFoldNotice(msg foldNoticeMsg) {
	switch {
	case msg.Text != "":
		m.host.SetNotice(msg.Text)
	case m.foldLine.NodeID == msg.NodeID && m.foldLine.Text != "":
		m.host.SetNotice(m.foldLine.Text)
	}
}

// shortMerged is the merge for the bottom line: the commit, the branch and
// the undo line, never the folder (a long path pushed the rest off the line).
// The log has the folder too.
func (f *agentFold) shortMerged() string {
	return firstNonEmpty(f.Short, f.Merged)
}

// ---- y when the merge can't be done: ask the parent ----

// foldAsk types the summary and a request to merge into the parent agent. No
// code changes.
func (m *State) foldAsk() tea.Cmd {
	f := m.fold
	p := f.Plan
	text := f.Summary + " Please merge branch " + p.Branch + " into your branch and resolve conflicts."
	cmd, ok := m.host.SendToAgent(p.ParentKey, fmt.Sprintf(foldPrefixFmt, p.ChildName), text)
	if !ok {
		return nil // the Agents view said why; the pane stays open
	}
	f.Phase = foldWorking
	id, project := p.ChildID, p.Project
	return func() tea.Msg { return foldSentMsg{NodeID: id, Project: project, Ask: true, Inner: cmd()} }
}

// handleFoldSent takes the result of typing into the parent. The Agents view's
// own message goes on to it; it sets its own line ("Replied to ..."), so the
// fold's line is set once more after it (foldNoticeMsg): the fold's result is
// what stays on the bottom line.
func (m *State) handleFoldSent(msg foldSentMsg) tea.Cmd {
	pass := func() tea.Msg { return msg.Inner }
	done, err := m.host.SendResult(msg.Inner)
	failed := done && err != nil
	why := ""
	if failed {
		why = common.CleanLine(err.Error(), 80)
	}
	again := func(text string) tea.Cmd {
		m.setFoldLine(msg.NodeID, text)
		id, project := msg.NodeID, msg.Project
		return tea.Sequence(pass, func() tea.Msg { return foldNoticeMsg{NodeID: id, Project: project, Text: text} })
	}
	if !msg.Ask { // after a merge: the pane may be gone already
		if failed {
			m.host.LogEvent("Fold: the summary was not delivered: " + why)
		}
		if f := m.foldOf(msg.NodeID); f != nil {
			// The cleanup has not ended: its line will say it. Should the
			// cleanup end before the Agents view takes pass, the empty
			// foldNoticeMsg puts that line back after it.
			f.Sending, f.Told, f.Untold = false, !failed, why
			id, project := msg.NodeID, msg.Project
			return tea.Sequence(pass, func() tea.Msg { return foldNoticeMsg{NodeID: id, Project: project} })
		}
		if o := m.foldTold; o != nil && o.NodeID == msg.NodeID {
			m.foldTold = nil
			return again(o.line(!failed, why))
		}
		if failed {
			return again("Merged, but the parent was not told: " + why)
		}
		return pass
	}
	f := m.foldOf(msg.NodeID)
	if f == nil {
		return pass
	}
	if failed {
		f.Phase = foldReady
		return again("The request to " + f.Plan.ParentName + " was not delivered (" + why + "); y tries again, n cancels")
	}
	p := f.Plan
	m.fold = nil
	m.markMergeAsked(f)
	m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + ": asked " + common.Quoted(p.ParentName) + " to merge " + p.Branch)
	return again("Asked " + p.ParentName + " to merge " + p.Branch + " because " + f.Why + "; nothing was merged here and " + p.ChildName + " keeps running. Its row says \"merged by parent\" once the merge lands")
}

// ---- p on a top-level agent: a pull request ----

// foldPR pushes the branch to origin and opens a pull request against the base
// branch with the summary as its body. The worktree and branch stay.
func (m *State) foldPR() tea.Cmd {
	f := m.fold
	g, err := m.foldGit()
	if err != nil {
		m.host.SetNotice(err.Error())
		return nil
	}
	f.Phase = foldWorking
	p, summary := f.Plan, f.Summary
	title := p.prTitle(summary)
	m.host.SetNotice("Pushing " + p.Branch + " and opening a pull request...")
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), foldTimeout)
		defer cancel()
		pushed, url, err := pushAndPR(ctx, g, p.Worktree, p.Branch, p.TargetBranch, title, summary)
		return foldPRMsg{NodeID: p.ChildID, Project: p.Project, Pushed: pushed, URL: url, Err: err}
	}
}

func (m *State) handleFoldPR(msg foldPRMsg) {
	f := m.foldOf(msg.NodeID)
	if f == nil {
		return
	}
	if msg.Pushed && errors.Is(msg.Err, errNotGitHub) {
		// Done as far as it can go: no retry opens a pull request.
		p := f.Plan
		m.fold = nil
		m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + ": " + p.Branch + " pushed; origin is not on GitHub, no pull request")
		m.host.SetNotice("Pushed " + p.Branch + " to origin; origin is not on GitHub, so no pull request was opened. Nothing was merged")
		return
	}
	if msg.Err != nil {
		f.Phase = foldReady
		m.host.SetNotice("No pull request for " + f.Plan.ChildName + ": " + common.CleanLine(msg.Err.Error(), 160))
		return
	}
	p := f.Plan
	m.fold = nil
	m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + ": pull request opened for " + p.Branch)
	m.host.SetNotice("Pull request opened: " + msg.URL + " (the agent, worktree and branch stay)")
}

// handleFoldSummaryEdited takes the edited summary.
func (m *State) handleFoldSummaryEdited(msg SummaryEditedMsg) bool {
	f := m.foldOf(msg.NodeID)
	if f == nil {
		return false
	}
	if msg.Err != nil {
		m.host.SetNotice("The editor failed: " + msg.Err.Error())
		return true
	}
	if text := strings.Join(strings.Fields(msg.Text), " "); text != "" {
		f.Summary = text
	}
	m.host.SetNotice("Summary edited. " + m.foldKeysHint())
	return true
}

// shortID is the first ten characters of a commit id.
func shortID(id string) string {
	if len(id) > 10 {
		return id[:10]
	}
	return id
}

// homeShort writes a folder under the user's home as ~/...
func homeShort(dir string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return "~/" + rel
		}
	}
	return dir
}

// statPaths are the files the child changed since its fork point.
func statPaths(fa *foldFacts) []string {
	if fa == nil {
		return nil
	}
	out := make([]string, 0, len(fa.Stats))
	for _, s := range fa.Stats {
		out = append(out, s.Path)
	}
	return out
}

// forkStats fills the diff stat against the fork point. A worktree agent that
// was started from the base branch (not branched from another agent) has no
// saved fork point; its fork point is then where its branch and the base
// branch last shared history, the same base D compares with.
func forkStats(ctx context.Context, g foldGit, p foldPlan, f *foldFacts) {
	fork := p.Fork
	if fork == "" && p.TargetBranch != "" {
		if mb, err := g.MergeBase(ctx, p.Worktree, p.TargetBranch); err == nil {
			fork = mb
		}
	}
	if fork == "" {
		f.StatsErr = "no fork point was recorded"
		return
	}
	var err error
	if f.Stats, f.StatsCut, err = g.DiffStat(ctx, p.Worktree, fork); err != nil {
		f.StatsErr = err.Error()
	}
}

// forkFailReason says in a few plain words why the copy of the session failed.
// Claude Code's own words go to the log, not the pane: they are long and name
// settings the owner did not touch.
func forkFailReason(err error) string {
	if err != nil && strings.Contains(err.Error(), "Code Mode") {
		return "its session was started in Code Mode and copying it failed"
	}
	return "its session could not be copied"
}

// summaryFailReason says in a few plain words why the summary failed. Claude
// Code's or Codex's own message goes to the log (the caller writes it); the
// pane and the notice get only this. Arbor's own reasons are already plain
// and pass through.
func summaryFailReason(err error) string {
	raw := err.Error()
	low := strings.ToLower(raw)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(low, w) {
				return true
			}
		}
		return false
	}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "it was stopped before it finished"
	case errors.As(err, new(*opencodep.ReportedError)):
		return strings.TrimRight(common.CleanLine(raw, 400), ".")
	case strings.HasPrefix(raw, "Arbor can't"), strings.HasPrefix(raw, "the transcript summary can't run"):
		return common.CleanLine(raw, 160)
	case has("not logged in", "/login", "signed in", "no_credential", "authentication"):
		return "the program that writes it is not signed in"
	case has("rate limit", "rate_limit", "usage limit", "overloaded", "429", "529"):
		return "the model is busy or over its usage limit; try again later"
	case has("executable file not found", "not installed", "no such file"):
		return "the program that writes it is not installed"
	}
	return "the model could not write it (its message is in the log)"
}
