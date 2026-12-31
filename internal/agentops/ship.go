package agentops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is P (commit, push and a pull request) and w (pause and resume)
// on an agent that works in its own worktree.
//
// The idea in plain words: P is "send this agent's work upstream": save what
// is unsaved on its own branch, push that one branch, open a pull request.
// w is "put this agent down and pick it up later": save its work, stop the
// agent, and keep its folder and branch exactly where they are, so that
// resuming can start the same conversation again in the same folder. Neither
// one merges anything or removes anything.
//
// Both use the fold's confirm pane (agentfold.go), with a different Mode.

// foldMode says what the open pane is for.
type foldMode int

const (
	modeFold       foldMode = iota // u: fold the branch back into its parent
	modeShip                       // P: commit, push, pull request
	modePause                      // w on a running agent
	modeResume                     // w on a paused agent (no question; the pane only shows progress)
	modeRestartAll                 // :restart (restartall.go)
)

const paneOpenWords = "A pane is already open"

func (m *State) paneRefusal() string {
	f := m.fold
	if f == nil || !f.working() || f.Plan.ChildName == "" {
		return paneOpenWords
	}
	doing := map[foldMode]string{modeFold: "folding", modeShip: "shipping", modePause: "pausing", modeResume: "resuming"}[f.Mode]
	if doing == "" {
		return paneOpenWords
	}
	return f.Plan.ChildName + " is still " + doing + "; try again in a moment"
}

// shipSummaryPrompt asks the fork of the agent for the commit message.
const shipSummaryPrompt = "Your work in this branch is about to be committed and pushed with a pull request. " +
	"Write a short description of it for the commit message and the pull request. " + summaryAsk

// The messages of P, pause and resume. Each carries the agent's node id. An
// answer for a pane that was closed meanwhile is dropped, except a resume's,
// which carries what it needs to be told and recorded without the pane.
type (
	shipDoneMsg struct {
		NodeID    string
		Project   string // the project whose tree holds the node (MsgProject)
		Commit    string
		Committed bool
		Pushed    bool
		URL       string
		Err       error
	}
	pauseDoneMsg struct {
		NodeID    string
		Project   string
		Commit    string
		Committed bool
		Stop      string // what happened to the tmux agent
		StopErr   error  // the stop was refused: nothing was stopped
		Err       error  // the commit failed: nothing was stopped
		Warn      string // the agent was put back from beside Arbor, with this warning
		Noted     string
	}
	resumeDoneMsg struct {
		Of      *resumeStart
		Told    bool
		NodeID  string
		Project string
		Added   bool // the worktree folder was put back
		// Pane is where it runs now: session, pane and process, with the
		// process's identity (Host.Identifier).
		Pane  tracking.Pane
		Fresh bool // it started as a new conversation: there was none to continue
		// Unsure says Arbor could not tell whether the process kept running
		// (the process list did not answer): it is recorded as resumed.
		Unsure   string
		Rejoined bool
		Err      error
		// ClaimKey is the start claim given back with this answer (startclaim.go).
		ClaimKey string
		Attempt  *tmuxdesk.Attempt
		// ID is the conversation the start continued.
		ID string
		// Report is the report the start gave the agent
		// (tmuxdesk.WithReportSink), zero when it gave none.
		Report tmuxdesk.Report
		Left   tracking.Left
		Answer *Answer
	}
)

type resumeStart struct {
	Plan foldPlan
	Mark startMark
}

// errNotGitHub is pushAndPR's answer when origin is not on GitHub: the push
// worked, and no retry can open a pull request. It names no address (a local
// origin's path pushed the rest of the bottom line off the screen).
var errNotGitHub = errors.New("origin is not a GitHub repository, so there is nowhere to open a pull request")

// pathExists reports whether something is at p.
func pathExists(p string) bool { _, err := os.Stat(p); return err == nil }

// shipRepoOf is the GitHub owner/name a push address names, "" for none
// (gitwork.GitHubRepo; tests point it at a local bare origin).
var shipRepoOf = gitwork.GitHubRepo

// pushAndPR pushes the branch to origin (never forced, only that branch) and
// opens a pull request for it against base. pushed says the push worked even
// when the pull request did not. A top-level fold's p key uses it too.
//
// It names exactly where it acts: the push goes only to origin's one push address (PushTarget), and
// the pull request is opened in the GitHub repository that address names,
// with head and base given to gh explicitly (PRCreateIn). So in a fork clone
// the pull request can never land in the upstream project.
func pushAndPR(ctx context.Context, g foldGit, worktree, branch, base, title, body string) (pushed bool, url string, err error) {
	remote, err := g.RemoteURL(ctx, worktree, "origin")
	if err != nil {
		return false, "", err
	}
	if err := g.PushTarget(ctx, worktree, "origin", remote); err != nil {
		return false, "", err
	}
	if err := g.Push(ctx, worktree, "origin", branch); err != nil {
		return false, "", err
	}
	repo := shipRepoOf(remote)
	if repo == "" {
		return true, "", errNotGitHub
	}
	url, err = g.PRCreateIn(ctx, worktree, repo, branch, base, title, body)
	return true, url, err
}

// ---- planning ----

// planOwn works out and checks what an agent with its own worktree is, or says
// why it can't be shipped or paused. needFolder is false for a resume (the
// folder may have been removed by hand and is put back).
func (m *State) planOwn(n *tree.Node, needFolder bool) (foldPlan, string) {
	ws := m.host.Workspace()
	info, ok := n.BranchInfo()
	proj := m.host.Project()
	switch {
	case n.Type == tree.NodeAgent && n.Status != tree.StatusFolded && !programs.ByRuntime(n.AgentRuntime).Allows(programs.Pause):
		return foldPlan{}, programs.ByRuntime(n.AgentRuntime).Rule(programs.Pause).Reason
	case n.Type != tree.NodeAgent || !ok || info.Worktree == "":
		return foldPlan{}, "Only an agent with its own worktree can do that"
	case n.Status == tree.StatusFolded:
		return foldPlan{}, "This agent is already folded"
	case !programs.ByRuntime(n.AgentRuntime).Allows(programs.Pause):
		// w, P and f all stop or fork the agent's program: a program the table
		// lets Arbor neither stop nor resume gets none of them.
		return foldPlan{}, programs.ByRuntime(n.AgentRuntime).Rule(programs.Pause).Reason
	case proj.IsPersonal() || !filepath.IsAbs(proj.Path):
		return foldPlan{}, "This needs a project folder"
	case !baseBranchRe.MatchString(info.Base) || strings.Contains(info.Base, ".."):
		return foldPlan{}, "The saved base branch is not usable"
	}
	check := checkOwnWorktreePath
	if needFolder {
		check = checkOwnWorktree
	}
	if err := check(ws.Home(), proj.ID, proj.Path, info.Worktree, info.Branch); err != nil {
		return foldPlan{}, strings.Replace(err.Error(), "not folding", "stopping", 1)
	}
	return foldPlan{
		ChildID: n.ID, ChildName: agentName(n), ChildKey: agentKey(n), Runtime: n.AgentRuntime,
		Title: common.CleanLine(n.Title, 70), ClaudeTitle: n.ClaudeTitle,
		Worktree: info.Worktree, Branch: info.Branch, Fork: info.Fork,
		Session: info.Session, Pane: info.Pane, PID: info.PID, RepoDir: proj.Path,
		TargetBranch: info.Base, Project: proj.ID, Flags: n.AgentFlags,
	}, ""
}

// ownWorktree reports whether n is an agent with a worktree of its own.
func ownWorktree(n *tree.Node) bool {
	info, ok := n.BranchInfo()
	return ok && info.Worktree != ""
}

// planFolder is planOwn for w on an agent Arbor started in the project folder
// itself (no worktree of its own). A pause there only stops the process and
// keeps the agent's record and conversation: nothing is committed (the folder
// is shared) and no folder or branch is touched, so it only needs to know
// which folder the agent works in and which process it is.
func (m *State) planFolder(n *tree.Node) (foldPlan, string) {
	proj := m.host.Project()
	dir := n.ClaudeCwd
	switch {
	case n.Type != tree.NodeAgent:
		return foldPlan{}, "Only an agent with its own worktree can do that"
	case n.Status == tree.StatusFolded:
		return foldPlan{}, "This agent is already folded"
	case !programs.ByRuntime(n.AgentRuntime).Allows(programs.Pause):
		return foldPlan{}, programs.ByRuntime(n.AgentRuntime).Rule(programs.Pause).Reason
	case !reports(n) && programs.ByRuntime(n.AgentRuntime).SharedFolderReason() != "":
		return foldPlan{}, tracking.SharedFolderRefusal(n)
	case proj.IsPersonal() || !filepath.IsAbs(proj.Path):
		return foldPlan{}, "This needs a project folder"
	case n.Process.TmuxSession == "" || n.Process.TmuxPane == "" || n.Process.TmuxPID <= 0:
		// Said before the folder: an agent Arbor has no start record of (a
		// claude --resume of an agent's conversation in another terminal, say)
		// is not Arbor's to stop, whatever its folder.
		return foldPlan{}, notInTmux + "stop it to pause it"
	case dir == "" || !filepath.IsAbs(dir):
		return foldPlan{}, "Arbor doesn't know which folder this agent works in, so it can't pause it"
	}
	return foldPlan{
		ChildID: n.ID, ChildName: agentName(n), ChildKey: agentKey(n), Runtime: n.AgentRuntime,
		Title: common.CleanLine(n.Title, 70), ClaudeTitle: n.ClaudeTitle,
		Worktree: dir, InFolder: true,
		Session: n.Process.TmuxSession, Pane: n.Process.TmuxPane, PID: n.Process.TmuxPID, RepoDir: proj.Path, Project: proj.ID,
		Flags: n.AgentFlags,
	}, ""
}

// planPause is the plan of w on n: its own worktree's, or its folder's.
func (m *State) planPause(n *tree.Node, needFolder bool) (foldPlan, string) {
	if n.Type == tree.NodeAgent && !ownWorktree(n) {
		return m.planFolder(n)
	}
	return m.planOwn(n, needFolder)
}

// ---- P: commit, push, pull request ----

// BeginShip is P on an agent node.
func (m *State) BeginShip() tea.Cmd {
	n := m.host.CursorNode()
	if m.fold != nil {
		m.host.SetNotice(m.paneRefusal())
		return nil
	}
	if m.refuseOutsideFold(n) {
		return nil
	}
	plan, why := m.planOwn(n, true)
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
	m.fold = &agentFold{Plan: plan, Phase: foldPreparing, Cancel: cancel, Mode: modeShip}
	m.host.SetNotice("Looking at " + plan.ChildName + "'s changes...")
	return func() tea.Msg {
		facts, err := prepareShip(ctx, g, plan)
		return foldPreparedMsg{NodeID: plan.ChildID, Project: plan.Project, Facts: facts, Err: err}
	}
}

// prepareShip reads (and writes nothing): the diff stat against the fork point,
// which includes uncommitted and new files, and how many files are uncommitted.
func prepareShip(ctx context.Context, g foldGit, p foldPlan) (*foldFacts, error) {
	ctx, cancel := context.WithTimeout(ctx, foldTimeout)
	defer cancel()
	on, err := claudecode.CurrentBranch(ctx, p.Worktree)
	if err != nil {
		return nil, err
	}
	if on != p.Branch {
		return nil, fmt.Errorf("the worktree is on %s, not the saved branch %s", common.CleanLine(on, 60), p.Branch)
	}
	changes, err := claudecode.Changes(ctx, p.Worktree, "HEAD")
	if err != nil {
		return nil, err
	}
	f := &foldFacts{Dirty: len(changes)}
	forkStats(ctx, g, p, f)
	return f, nil
}

// foldNoSummary handles a summary that can't be had. A fold closes with the
// notice. P keeps going with a plain message the owner can edit, since the
// commit and the pull request make sense without a model's words (a paused or
// ended agent has no session to copy).
func (m *State) foldNoSummary(why, notice string) tea.Cmd {
	f := m.fold
	if f == nil || f.Mode != modeShip {
		m.closeFold()
		m.host.SetNotice(notice)
		return nil
	}
	f.Summary = "Changes from " + f.Plan.ChildName + " on " + f.Plan.Branch + "."
	f.Forked, f.Tail, f.NoFork, f.Phase = false, false, why, foldReady
	m.host.SetNotice("No summary was written (" + common.CleanLine(why, 100) + "). " + m.shipHint())
	return nil
}

// commitMessage is the message of the commit P makes: the title, then the
// summary, with mentions and closing words broken by a hidden character.
func (p foldPlan) commitMessage(summary string) string {
	return gitwork.DefuseCommitText(p.prTitle(summary) + "\n\n" + summary)
}

// prTitle is the title of the commit and the pull request: the node's title,
// unless that is empty or one word that is only the agent's name (an agent
// started with c is titled by its name, "wm"), which says nothing about the
// change; then the
// summary's first sentence, cut to 70 characters.
func (p foldPlan) prTitle(summary string) string {
	title := strings.TrimSpace(p.Title)
	if title != "" && (strings.ContainsAny(title, " \t") || title != p.ChildName) {
		return title
	}
	if ct := common.CleanLine(p.ClaudeTitle, 70); ct != "" && ct != p.ChildName { // Claude Code's own short title
		return ct
	}
	first := neutralTitle(firstSentence(strings.Join(strings.Fields(summary), " ")))
	if first == "" {
		return firstNonEmpty(title, p.ChildName)
	}
	return first
}

// neutralTitle makes a summary's first sentence read as a title: "I created
// x" becomes "Created x". A sentence that fits maxTitleRunes stays whole; a
// longer one ends at its last whole clause (the last comma, when that leaves
// 30 characters or more), or is cut at the last word break that fits and ends
// with "…".
const maxTitleRunes = 72

func neutralTitle(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), ".!?")
	for _, subject := range []string{"I ", "We ", "I've ", "We've "} {
		if rest, ok := strings.CutPrefix(s, subject); ok && rest != "" {
			r := []rune(rest)
			s = strings.ToUpper(string(r[0])) + string(r[1:])
			break
		}
	}
	r := []rune(s)
	if len(r) <= maxTitleRunes { // the whole sentence fits: keep it whole
		return s
	}
	cut := string(r[:maxTitleRunes-1])                                       // room for the mark
	if i := strings.LastIndexByte(string(r[:maxTitleRunes]), ','); i >= 30 { // a whole clause that is long enough
		return strings.TrimRight(string(r[:i]), " ,;:-")
	}
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:-") + "…"
}

// firstSentence is text up to its first sentence end: a mark followed by a
// space ("b.txt" is no end), where the word before is not an abbreviation
// such as "e.g." or "i.e.".
func firstSentence(text string) string {
	for i := 0; i+1 < len(text); i++ {
		if !strings.ContainsRune(".!?", rune(text[i])) || text[i+1] != ' ' {
			continue
		}
		word := strings.ToLower(text[strings.LastIndexByte(text[:i], ' ')+1 : i+1])
		switch word {
		case "e.g.", "i.e.", "etc.", "vs.", "cf.", "(e.g.", "(i.e.":
			continue
		}
		return text[:i]
	}
	return text
}

// ---- w: pause and resume ----

// PauseOrResume is w on an agent node: a running agent is paused after y/n, a
// paused one is resumed.
func (m *State) PauseOrResume() tea.Cmd {
	n := m.host.CursorNode()
	if m.fold != nil {
		m.refuse(notBack(m.paneRefusal()))
		return nil
	}
	if m.refusedBelowShell(n) {
		return nil
	}
	if why := pauseKindRefusal(n); why != "" { // before every path below: none of them is for this program
		m.refuse(notBack(why))
		return nil
	}
	if n.Paused && m.healCutStops() {
		if m.host.Persist(); !n.Paused {
			return nil
		}
	}
	if m.refusedInBackground(n) {
		return nil
	}
	switch {
	case n.StoppedByRestart: // its process ended with a restart: start it again (restore.go)
		return m.restoreOne(n)
	case n.Outside: // an agent Arbor did not start: stop it politely, after a stronger y/n (outside.go)
		return m.askOutsideStop(n)
	case n.Paused && n.Type == tree.NodeAgent && !ownWorktree(n) && n.Process.TmuxSession != "" && n.Process.TmuxPane != "":
		// An agent Arbor started in the project folder, paused by w (or
		// stopped by a :restart that could not start it again): resumed under
		// its own name, with its own skip and flags (planFolder). One that was
		// adopted keeps only its tmux name, no pane, and is resumed below.
		return m.startResume(n)
	case resumable(n) && !programs.ByRuntime(n.AgentRuntime).Learns(programs.ConversationListed):
		if n.Paused {
			return m.startResume(n)
		}
		return m.reviveAndRestore(n)
	case resumable(n):
		return m.startOutsideResume(n)
	case n.Paused:
		return m.startResume(n)
	}
	return m.startPause(n)
}

// pauseKindRefusal is why w does nothing with an agent of this program (the
// record's own word, asked of the programs table): it can't be paused, and
// a paused or stopped one can't be brought back. "" when w may go on to its
// usual checks (a program the table lets Arbor pause).
func pauseKindRefusal(n *tree.Node) string {
	if n == nil {
		return ""
	}
	k := programs.ByRuntime(n.AgentRuntime)
	switch {
	case k.Allows(programs.Pause) && n.Outside && k.Learns(programs.ConversationNamed):
		return tracking.NamedUnknown(n)
	case k.Allows(programs.Pause) && namedUnknown(n) != "":
		return namedUnknown(n)
	case k.Allows(programs.Pause):
		return ""
	case n.Paused || n.StoppedByRestart:
		return k.Rule(programs.BringBack).Reason
	}
	return k.Rule(programs.Pause).Reason
}

// PauseRunning is the pause of w and nothing else, for a project's pause (the
// shell's w on a heading): the cursor's agent is paused with no question of
// its own (the owner answered the project's), through the same checks and
// the same stop as w and its y. It never resumes, restores or stops an agent
// Arbor did not start: an agent that is not a running agent Arbor started is
// refused, with the reason as the notice. The check and the start of the stop
// happen in this one call, under the lock the shell holds for it. started is
// true when the pause is under way (cmd carries its stop; pauseDoneMsg ends
// it).
func (m *State) PauseRunning() (cmd tea.Cmd, started bool) {
	n := m.host.CursorNode()
	why := ""
	switch {
	case m.fold != nil:
		why = m.paneRefusal()
	case n == nil || n.Type != tree.NodeAgent:
		why = "Arbor has no record of it"
	case n.Paused:
		why = "paused already"
	case n.StoppedByRestart:
		why = "a restart stopped it (w on its row brings it back)"
	case n.Outside:
		why = "Arbor did not start it (w on its row asks first)"
	case !hasProcess(n):
		why = "it is not running"
	}
	if why != "" {
		m.refuse(notPaused(why))
		return nil, false
	}
	m.startPause(n)
	if f := m.fold; f == nil || f.Mode != modePause || f.Phase != foldReady {
		return nil, false // startPause refused, and said why
	}
	cmd = m.pauseRun()
	if f := m.fold; f == nil || f.Phase != foldWorking {
		m.closeFold() // pauseRun refused (no session id yet, git), and said why
		return nil, false
	}
	return cmd, true
}

// startPause opens the question.
func (m *State) startPause(n *tree.Node) tea.Cmd {
	if m.refusedBelowShell(n) {
		return nil
	}
	if tracking.IdentityUnknown(n) { // written while ps could not read its process: a poll reads it first
		m.refuse(notPaused(tracking.UnknownIdentityWords))
		return nil
	}
	plan, why := m.planPause(n, true)
	if why != "" {
		m.refuse(notPaused(why))
		return nil
	}
	if why := m.startAgainRefusal(n); why != "" {
		m.refuse(notPaused("Not paused, as it could not be resumed later: " + why))
		return nil
	}
	if plan.Session == "" || plan.Pane == "" || plan.PID <= 0 {
		m.refuse(notPaused(notInTmux + "stop it to pause it"))
		return nil
	}
	if why := m.backgroundWhy(pauseProcessPID(n)); why != "" {
		m.refuse(notPausedNamed(plan.ChildName, why))
		return nil
	}
	// The id its own program knows the session by (for Claude Code that is not
	// the id the Agents view lists it under), found now while the agent is
	// listed and saved with the pause, so resume can continue that session.
	//
	// It is only taken from a source that is provably Arbor's own agent: the
	// pane the listing shows must be the pane Arbor recorded, and the folder it
	// runs in must be the worktree. A same-named session of the owner's, in
	// another folder or pane, is never read from (and nothing is saved from it).
	//
	// An agent Arbor has just started again (:restart, w, R) is not listed
	// yet, so the listing can't confirm its pane and folder: its record is
	// what Arbor started (the tmux session, pane and process, and the
	// conversation it continued). Skipping that check is safe only because
	// the stop (Host.StopStartedAgent, tmuxdesk StopStarted) refuses unless
	// the pane in that session still runs the very pid Arbor recorded; keep
	// that check if this is ever changed.
	if justStarted(n) {
		// Right after :close its new conversation's id is the one :close gave
		// it (or, for a start given none, comes with the next poll: pauseRun
		// reads it again then; case "pause right after close" in agent-tracking.md).
		plan.ResumeID = n.ResumeID
	} else {
		src := m.host.SideSource(plan.ChildKey, maxSideTail)
		if m.startedUnlisted(n, src.ListedPane) {
			src.ListedPane, src.Folder = plan.Pane, plan.Worktree
		}
		if src.ListedPane != plan.Pane || !sameFolder(realOrClean(src.Folder), realOrClean(plan.Worktree)) {
			m.refuse(notPaused("Arbor can't confirm which running agent this is (its tmux pane or folder doesn't match what Arbor recorded), so it is not paused"))
			return nil
		}
		if programs.ByRuntime(plan.Runtime).Learns(programs.ConversationListed) {
			if plan.ResumeID = src.Fork; plan.ResumeID == "" {
				m.refuse(notPaused("Arbor can't find this agent's session id yet, so it could not resume it later; try again in a moment"))
				return nil
			}
		}
	}
	if !programs.ByRuntime(plan.Runtime).Learns(programs.ConversationListed) {
		id, why := m.conversationNow(n)
		if why != "" {
			m.refuse(notPaused("Not paused, as it could not be resumed later: " + why))
			return nil
		}
		plan.ResumeID = id
	}
	if plan.InFolder {
		if _, err := os.Stat(plan.Worktree); err != nil {
			m.refuse(notPaused("The folder " + homeShort(plan.Worktree) + " is not there, so the agent could not be resumed later; it is not paused"))
			return nil
		}
	} else if _, err := m.foldGit(); err != nil {
		m.refuse(notPaused(err.Error()))
		return nil
	}
	if why := m.pauseIdleWhy(plan); why != "" {
		m.refuse(notPausedNamed(plan.ChildName, why))
		return nil
	}
	m.fold = &agentFold{Plan: plan, Phase: foldReady, Mode: modePause, Left: m.leftOutIn(n, plan.ChildName, plan.ResumeID, plan.Worktree)}
	m.host.SetNotice(m.shipHint())
	return nil
}

func pauseProcessPID(n *tree.Node) int {
	if n.Process.AgentPID > 1 {
		return n.Process.AgentPID
	}
	return n.Process.TmuxPID
}

func (m *State) PauseBackgroundWhy(n *tree.Node) string {
	if why := m.belowShellWhy(n); why != "" {
		return why
	}
	pid := pauseProcessPID(n)
	if pid <= 1 {
		return ""
	}
	return m.backgroundWhy(pid)
}

func (m *State) pauseIdleWhy(p foldPlan) string {
	q := programs.ByRuntime(p.Runtime).Quit()
	c, ok := m.host.(QuitChecker)
	if !q.OnlyIdle || !ok {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), foldTimeout)
	defer cancel()
	why := c.QuitBlocked(ctx, p.Session, p.Pane, p.PID, q)
	if why == "" {
		return ""
	}
	return why + "; Arbor left it as it was"
}

func (m *State) pauseBackgroundWhy(name string, pid int) string {
	why := m.backgroundWhy(pid)
	if why == "" {
		return ""
	}
	return notPausedNamed(name, why).Sentence()
}

func (m *State) pauseConversation(n *tree.Node, p foldPlan) (id, why string) {
	switch {
	case !programs.ByRuntime(p.Runtime).Learns(programs.ConversationListed):
		return m.conversationNow(n)
	case justStarted(n):
		return n.ResumeID, ""
	}
	src := m.host.SideSource(agentKey(n), maxSideTail)
	if m.startedUnlisted(n, src.ListedPane) {
		src.ListedPane, src.Folder = p.Pane, p.Worktree
	}
	switch {
	case src.ListedPane != p.Pane || !sameFolder(realOrClean(src.Folder), realOrClean(p.Worktree)):
		return "", "Arbor can't confirm which running agent this is any more (its tmux pane or folder doesn't match what Arbor recorded)"
	case src.Fork == "":
		return "", "Arbor can't find this agent's session id any more"
	}
	return src.Fork, ""
}

// pauseRun is y on the pause question: commit, then stop only the agent Arbor
// recorded. The worktree and the branch are never touched beyond the commit.
func (m *State) pauseRun() tea.Cmd {
	f := m.fold
	if f.Plan.ResumeID == "" {
		// Asked right after a start (:close's new conversation): the poll
		// since then has read the conversation's id, or there is none yet.
		if n := m.host.Tree().Get(f.Plan.ChildID); n != nil {
			f.Plan.ResumeID = n.ResumeID
		}
		if f.Plan.ResumeID == "" {
			m.refuse(notPaused("Arbor can't find this agent's session id yet, so it could not resume it later; try again in a moment"))
			return nil
		}
	}
	var g foldGit
	if !f.Plan.InFolder { // an agent in the project folder: nothing is committed
		var err error
		if g, err = m.foldGit(); err != nil {
			return m.dropPause(notPaused(err.Error()))
		}
	}
	if n := m.host.Tree().Get(f.Plan.ChildID); n != nil {
		id, why := m.pauseConversation(n, f.Plan)
		if why != "" {
			return m.dropPause(notPaused("Not paused, as it could not be resumed later: " + why))
		}
		f.Plan.ResumeID = id
		if sharesFolder(n) {
			n.ResumeID, n.ResumeSince = id, ""
			m.host.Persist()
		}
	}
	p, host := f.Plan, m.host
	noted, err := m.noteStop(m.host.Tree().Get(p.ChildID), stopNote{For: stopToPause})
	if err != nil {
		return m.dropPause(notPausedNamed(p.ChildName, err.Error()))
	}
	f.Phase, f.answer = foldWorking, m.asked
	m.host.SetNotice("Pausing " + p.ChildName + "...")
	// The commit and the stop run once, whoever asks first: the command
	// Bubbletea runs, or FinishPause on the way out, which then records the
	// pause itself, so a stop that began always ends as a paused record.
	job := &pauseJob{work: func() pauseDoneMsg {
		out := pauseWork(g, p, host)
		out.Noted = noted
		return out
	}}
	f.pause = job
	return func() tea.Msg { return job.run() }
}

func (m *State) dropPause(o Outcome) tea.Cmd {
	m.closeFold()
	m.refuse(o)
	return nil
}

// pauseJob is the one run of a pause's commit and stop (pauseRun).
type pauseJob struct {
	once sync.Once
	work func() pauseDoneMsg
	out  pauseDoneMsg
}

// run runs the work the first time it is called and waits for it; every
// call returns its answer.
func (j *pauseJob) run() pauseDoneMsg {
	j.once.Do(func() { j.out = j.work() })
	return j.out
}

// FinishPause ends a pause under way where it stands, on the way out of
// Arbor (q, :quit, Ctrl+C, a signal): its commit and stop are run here if
// Bubbletea has not run them yet (the owner's y asked for them), or waited
// for, and their answer is recorded
// as if it had come back, so an agent whose stop began is paused on disk
// (w resumes it), never left stopped with no record. It reports whether a
// pause was under way.
func (m *State) FinishPause() bool {
	f := m.fold
	if f == nil || f.Mode != modePause || f.Phase != foldWorking || f.pause == nil {
		return false
	}
	m.handlePauseDone(f.pause.run())
	return true
}

// SettlePause waits for a pause under way's commit and stop (runs them if
// they have not begun) and records nothing: FinishPause records them, under
// the project's lock, once the caller has it. It gives the agent's name, the
// conversation w would resume, and whether the agent was stopped; ok is false
// when no pause is under way.
func (m *State) SettlePause() (name, resumeID string, stopped, ok bool) {
	f := m.fold
	if f == nil || f.Mode != modePause || f.Phase != foldWorking || f.pause == nil {
		return "", "", false, false
	}
	out := f.pause.run()
	return f.Plan.ChildName, f.Plan.ResumeID, out.Err == nil && out.StopErr == nil && stopResultOf(out.Stop) == stopStopped, true
}

// pauseWork is a pause's commit and stop (pauseRun), off the screen thread.
func pauseWork(g foldGit, p foldPlan, host Host) pauseDoneMsg {
	{
		ctx, cancel := context.WithTimeout(context.Background(), foldTimeout)
		defer cancel()
		out := pauseDoneMsg{NodeID: p.ChildID, Project: p.Project}
		if !p.InFolder {
			if on, err := claudecode.CurrentBranch(ctx, p.Worktree); err != nil || on != p.Branch {
				out.Err = errors.New("the worktree is not on " + p.Branch)
				return out
			}
			c, err := g.CommitAll(ctx, p.Worktree, "arbor: pause")
			if err != nil {
				out.Err = err
				return out
			}
			out.Commit, out.Committed = c.Commit, c.Changed
		}
		// A pane shown beside Arbor sits in Arbor's session, where the stop's
		// session check would refuse it: put it back first, and pause only if
		// that worked.
		if err := host.PutBackShown(ctx, p.Pane); err != nil {
			// A warning (only the window's layout was not restored) means the
			// agent is back, so the pause goes on; the notice tells the user.
			var w interface{ IsWarning() bool }
			if !errors.As(err, &w) || !w.IsWarning() {
				out.StopErr = errors.New("could not put the agent back from beside Arbor (" + common.CleanLine(err.Error(), 100) + ")")
				return out
			}
			out.Warn = common.CleanLine(err.Error(), 100)
		}
		stop, err := stopOwnAgent(ctx, host, p.Runtime, p.Session, p.Pane, p.PID, programs.ByRuntime(p.Runtime).Quit().OnlyIdle)
		if err != nil {
			out.StopErr = err
			return out
		}
		out.Stop = stop
		return out
	}
}

func stopOwnAgent(ctx context.Context, host Host, runtime, session, pane string, pid int, onlyIdle bool) (string, error) {
	k := programs.ByRuntime(runtime)
	q, ok := host.(StartedQuitter)
	if !ok || !k.Learns(programs.ConversationNamed) && !k.Quit().OnlyIdle || !k.Quit().Set() {
		return host.StopStartedAgent(ctx, session, pane, pid)
	}
	if c, ok := host.(QuitChecker); ok && onlyIdle {
		if why := c.QuitBlocked(ctx, session, pane, pid, k.Quit()); why != "" {
			return "", errors.New(why + "; Arbor left it as it was")
		}
	}
	ctx = tmuxdesk.WithQuitKeepingText(ctx)
	if onlyIdle {
		ctx = tmuxdesk.WithQuitOnlyAtRest(ctx)
	}
	stop, try, err := q.QuitStartedAgent(ctx, session, pane, pid, k.Quit())
	if err != nil {
		return "", err
	}
	if try.Quit {
		return WasStopped + " with its own " + k.Quit().Typed, nil
	}
	return stop, nil
}

func (m *State) handlePauseDone(msg pauseDoneMsg) {
	defer m.stopAnswered(msg.Noted)
	f := m.foldOf(msg.NodeID)
	if f == nil || f.Mode != modePause {
		return
	}
	p := f.Plan
	m.fold = nil
	saved := ""
	if msg.Committed {
		saved = " Its changes were committed on " + p.Branch + " (" + shortID(msg.Commit) + ")."
	}
	warned := ""
	if msg.Warn != "" {
		warned = ". It was put back from beside Arbor, but " + msg.Warn
	}
	switch {
	case msg.Err != nil:
		m.tell(f.answer, Outcome{Kind: NotPaused, Lead: notPausedLead, Reason: common.CleanLine(msg.Err.Error(), 160) + ". " + p.ChildName + " keeps running"})
		return
	case msg.StopErr != nil:
		m.tell(f.answer, Outcome{Kind: NotPaused, Lead: notPausedLead, Name: p.ChildName, Reason: common.CleanLine(msg.StopErr.Error(), 160) + "; nothing was stopped." + saved})
		m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + ": pause refused (" + common.CleanLine(msg.StopErr.Error(), 100) + ")")
		return
	}
	if stopResultOf(msg.Stop) != stopStopped {
		// Arbor's own pane was not the one stopped (it had ended, or another
		// agent has its name): nothing is saved and nothing is paused.
		m.tell(f.answer, Outcome{Kind: NotPaused, Lead: notPausedLead, Name: p.ChildName, Reason: "the agent Arbor started " + common.CleanLine(msg.Stop, 120) + "." + saved})
		return
	}
	t := m.host.Tree()
	n := t.Get(p.ChildID)
	if n == nil {
		return
	}
	n.Paused = true
	m.notePaused(n)
	tracking.Stopped(n) // its listing is the paused row's until the next poll drops it (tracking Index.Stopped)
	if p.ResumeID != "" {
		moveTo(n, p.ResumeID)
	}
	_ = t.SetClaudeState(n.ID, "paused", tree.StatusIdle)
	m.host.Persist()
	if p.InFolder {
		m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + " paused in " + p.Worktree + " (nothing committed)")
		m.tell(f.answer, Outcome{Kind: WasPaused, Lead: "Paused ", Name: p.ChildName, Tail: ": the agent " + msg.Stop + ". Its conversation is kept and nothing was committed; w resumes it in " + homeShort(p.Worktree) + warned})
		return
	}
	m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + " paused: " + p.Branch + " kept, folder " + p.Worktree + " kept")
	m.tell(f.answer, Outcome{Kind: WasPaused, Lead: "Paused ", Name: p.ChildName, Tail: ": the agent " + msg.Stop + "." + saved + " Its folder and branch stay; w resumes it" + warned})
}

// resumeProgram is the program w resumes a paused agent with (its own word;
// "" is Claude Code's "claude"), or why it can't: a program the table does
// not let w pause and resume is refused here too, not only by planPause, so
// its record is never resumed as a Claude agent.
func resumeProgram(saved string) (runtime, why string) {
	k := programs.ByRuntime(saved)
	if !k.Allows(programs.Pause) {
		return "", k.Rule(programs.Pause).Reason
	}
	return k.Runtime, ""
}

// resumingWords is the notice while w resumes the agent called name: a Claude
// Code conversation is checked against the other running Claude agents; one
// learned from its program's own files is read there again.
func resumingWords(name string, k programs.Kind) string {
	if k.Learns(programs.ConversationListed) {
		return "Resuming " + name + "... (checking that no other Claude has its conversation)"
	}
	if k.Learns(programs.ConversationNamed) {
		return "Resuming " + name + "... (continuing the " + k.Name + " session Arbor named for it)"
	}
	if k.Learns(programs.ConversationHeld) {
		return "Resuming " + name + "... (checking that no other " + k.Name + " has its session open)"
	}
	return "Resuming " + name + "... (checking its " + k.Name + " conversation is still the only one in its folder)"
}

// reportedResumingWords is resumingWords for an agent whose own process
// reported its conversation (reports): what is checked is that the program's
// file of that conversation is still there for its folder.
func reportedResumingWords(name string, k programs.Kind) string {
	return "Resuming " + name + "... (checking that the " + k.Name + " conversation it reported is still in " + k.Name + "'s folder)"
}

// startResume starts a paused agent again, with no question: nothing is lost
// by resuming.
func (m *State) startResume(n *tree.Node) tea.Cmd {
	plan, why := m.planPause(n, false)
	if why != "" {
		m.refuse(notBack(why))
		return nil
	}
	runtime, why := resumeProgram(plan.Runtime)
	if why != "" {
		m.refuse(notBack(why))
		return nil
	}
	if n.ResumeID == "" && programs.ByRuntime(runtime).Learns(programs.ConversationListed) {
		m.refuse(notBack("Arbor did not save this agent's session id when it was paused, so it can't resume it"))
		return nil
	}
	id, why := m.conversationNow(n)
	if id == "" {
		m.refuse(Outcome{Kind: NotBack, Lead: notResumedLead, Reason: why, Tail: ". It stays paused"})
		return nil
	}
	reported, oldReport := reports(n), n.ReportAs
	var g foldGit
	if !plan.InFolder { // a worktree removed by hand is put back; the project folder is never made
		var err error
		if g, err = m.foldGit(); err != nil {
			m.refuse(notBack(err.Error()))
			return nil
		}
	}
	name := firstNonEmpty(plan.Session, strings.TrimPrefix(plan.Branch, "arbor/"), plan.ChildName)
	// The start claim (startclaim.go), from here until handleResumeDone has
	// written the answer: another window, or a second w here, starts nothing.
	key := startClaimKey(n, plan.Project)
	if held := m.claimStart(key, plan.ChildName); held.Kind != NoOutcome {
		m.refuse(held)
		return nil
	}
	of := &resumeStart{Plan: plan, Mark: markOf(n)}
	m.fold = &agentFold{Plan: plan, Phase: foldWorking, Mode: modeResume, Resume: of}
	words := resumingWords(plan.ChildName, programs.ByRuntime(runtime))
	if reported {
		words = reportedResumingWords(plan.ChildName, programs.ByRuntime(runtime))
	}
	left := m.leftOutIn(n, plan.ChildName, id, plan.Worktree)
	m.host.SetNotice(words + left.Words())
	host, skip := m.host, n.SkipPermissions && !left.Barred // skip: this very agent's own record, never another's by name
	identify, runs, panes := host.Identifier(), m.conversationHeld(), host.PaneReader()
	want := rejoinWant{Folder: plan.Worktree, Names: ownNames(n)}
	attempt, handover := m.resumeAttempt(n, plan.Project, runtime, name, plan.Worktree), n.Handover
	answer := m.asked
	job := m.trackStart(key, plan.ChildName, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*foldTimeout)
		defer cancel()
		out := resumeDoneMsg{Of: of, Left: left, NodeID: plan.ChildID, Project: plan.Project, ClaimKey: key, Attempt: attempt, ID: id, Answer: answer}
		ctx = tracking.WithHandover(tracking.StartAgainContext(tmuxdesk.WithAttempt(ctx, attempt), left), handover, &out.Told)
		ctx = tmuxdesk.WithReportSink(ctx, &out.Report)
		if reported {
			ctx = tmuxdesk.WithOldReport(tmuxdesk.WithReported(ctx, id), oldReport)
		}
		// A process that already has the conversation (one this window
		// started before it quit mid-start, a hand claude --resume, a
		// headless claude -p) is never joined by a second one.
		if err := runs(id, plan.Worktree); err != nil {
			out.Err = tmuxdesk.NothingStarted(err)
			return out
		}
		if why, found := codexAlreadyRuns(ctx, runtime, id); why != "" {
			pane, why := rejoinPane(ctx, found, panes, identify, want)
			if why != "" {
				out.Err = tmuxdesk.NothingStarted(&refusedError{why, ConversationRuns})
				return out
			}
			out.Pane, out.Rejoined = pane, true
			return out
		}
		// Put the folder back at the same path when it was removed (restore.go).
		if !plan.InFolder {
			if out.Added, out.Err = putBackWorktree(ctx, g, plan.RepoDir, plan.Worktree, plan.Branch); out.Err != nil {
				out.Err = tmuxdesk.NothingStarted(out.Err)
				return out
			}
		}
		out.Pane.Session, out.Pane.ID, out.Pane.First.PID, out.Fresh, out.Err = host.ResumePaused(ctx, runtime, id, plan.Worktree, name, skip)
		if out.Err == nil && out.Pane.First.PID > 1 {
			out.Pane.First.Start, out.Pane.Server = identify(ctx, out.Pane.First.PID)
			why, unsure := resumeEndedAtOnce(ctx, identify, out.Pane.First.PID, out.Pane.First.Start, startedGone(host))
			if why != "" {
				out.Err = tmuxdesk.NothingStarted(errors.New(why))
			}
			out.Unsure = unsure
		}
		return out
	})
	return job.cmd()
}

const ResumeMayHaveStarted = " It may have started anyway; look at its row"

func resumeFailedTail(err error) string {
	if tmuxdesk.StartedNothing(err) {
		return " It stays paused"
	}
	return ResumeMayHaveStarted
}

type ConversationAsker interface {
	AskConversation() func(id, dir string) (why string, refusal Refusal)
}

func (m *State) conversationHeld() func(id, dir string) error {
	var ask func(id, dir string) (string, Refusal)
	if a, ok := m.host.(ConversationAsker); ok {
		ask = a.AskConversation()
	} else if check := m.host.ConversationCheck(); check != nil {
		ask = func(id, dir string) (string, Refusal) { return check(id, dir), ConversationRuns }
	}
	return func(id, dir string) error {
		if id == "" || ask == nil {
			return nil
		}
		if why, refusal := ask(id, dir); why != "" {
			return &refusedError{why, refusal}
		}
		return nil
	}
}

func (m *State) handleResumeDone(msg resumeDoneMsg) {
	// The claim goes back as this message ends: it is handled under the
	// project's lock, so another window sees what is written here before it
	// can take the claim. Every answer gives it back, whatever it says.
	defer m.releaseStart(msg.ClaimKey)
	f := m.foldOf(msg.NodeID)
	mine := f != nil && f.Mode == modeResume && f.Resume == msg.Of
	var p foldPlan
	switch {
	case msg.Of != nil:
		p = msg.Of.Plan
	case mine:
		p = f.Plan
	}
	if msg.Attempt != nil {
		defer m.answerAttempt(msg.Attempt, msg.Project, msg.NodeID, p.ChildName, msg.Err)
	}
	if mine {
		m.fold = nil
	} else if msg.Of == nil {
		return
	}
	back, putBack := "", ""
	if msg.Added {
		putBack = ". The worktree folder was put back at " + p.Worktree
		back = " The worktree folder was put back at " + p.Worktree + "."
	}
	n := m.host.Tree().Get(p.ChildID)
	if msg.Of != nil {
		n = m.recordStillAt(msg.Of.Mark, func(n *tree.Node) bool { return n.Paused })
	}
	if n == nil {
		if msg.Err != nil {
			m.tellNotResumedUnrecorded(msg.Answer, p.ChildName, msg.Err, putBack)
			return
		}
		m.tellResumedUnrecorded(msg.Answer, p.ChildName, msg.Pane, msg.Rejoined, msg.Unsure)
		return
	}
	if msg.Err != nil {
		m.startAnswered(n, msg.Err)
		if m.takeReport(n, msg.Report) {
			m.host.Persist()
		}
		m.tell(msg.Answer, startOutcome(notResumedLead, p.ChildName, msg.Err, 400, putBack, "."+resumeFailedTail(msg.Err)).recordAt(msg.NodeID, n))
		return
	}
	t := m.host.Tree()
	if msg.Rejoined {
		if why := m.rowTakenWhy(n, msg.Pane); why != "" {
			m.tell(msg.Answer, Outcome{Kind: NotBack, Refusal: ConversationRuns, Lead: notResumedLead, Name: p.ChildName,
				Reason: ConversationAlreadyRuns + " in pane " + msg.Pane.ID + " of " + common.Quoted(msg.Pane.Session) + ", " + why, Tail: ". It stays paused"})
			return
		}
	}
	n.Paused = false
	m.startAnswered(n, nil)
	if msg.Fresh {
		setAsideEmpty(n) // restore.go: the new conversation's id comes with the next poll
	} else {
		keepContinued(n, msg.ID)
	}
	if !msg.Rejoined {
		tracking.HandoverMoved(n, msg.Told, n.ResumeID)
	}
	m.takeReport(n, msg.Report)
	had := firstNonEmpty(p.Session, strings.TrimPrefix(p.Branch, "arbor/"), p.ChildName) // the name it was resumed under
	n.SkipPermissions = n.SkipPermissions && !msg.Left.Barred
	tracking.WriteProcess(n, tracking.Written{Pane: msg.Pane, At: time.Now()}) // a new process
	m.noteOwnStart(n)
	if msg.Pane.Session != "" {
		// Like a freshly started agent: known by its tmux name until the poll
		// lists it, then adopted (the listing id of a resumed agent is not
		// promised to be the old one). Its id stays, so the node is still saved
		// if the project is switched before then (restore.go).
		startedAs(n, msg.Pane.Session)
		noteResumed(m.host, n, had, p.Pane, p.Worktree, msg.Pane)
	}
	_ = t.SetClaudeState(n.ID, "", tree.StatusIdle)
	m.host.Persist()
	if msg.Rejoined {
		m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + ": its conversation already ran in pane " + msg.Pane.ID + " of " + common.Quoted(msg.Pane.Session) + ", so its record follows it there")
		m.tell(msg.Answer, cameBack(CameBack, p.ChildName, ": its conversation was already running in "+common.CleanLine(msg.Pane.Session, 30)+", so its row follows it there; nothing new was started"))
		return
	}
	left := saidModel(msg.Left, n).Words()
	where := "in its worktree"
	if p.InFolder {
		where = "in " + homeShort(p.Worktree)
	}
	kind := CameBack
	if msg.Unsure != "" {
		kind = CameBackUnsure
		back += " " + msg.Unsure + "."
	}
	if why := m.host.StartNote(msg.Pane.Session); why != "" { // it landed under another name (tmuxdesk RestoreRecorded)
		where += " as " + common.CleanLine(msg.Pane.Session, 30) + " (" + why + ")"
	} else if s := msg.Pane.Session; s != "" && s != had && s != tmuxdesk.ClashPlainName(had, n.AskedName) {
		where += " as " + common.CleanLine(s, 30) + " (the name " + common.CleanLine(had, 30) + " is taken)"
	}
	if msg.Fresh {
		m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + " resumed in " + p.Worktree + ", started fresh: it had no conversation to continue" + tracking.ToldWords(msg.Told) + left)
		m.tell(msg.Answer, cameBack(CameBackFresh, p.ChildName, " "+where+", started fresh: it had no conversation to continue"+tracking.ToldWords(msg.Told)+left+msg.Left.WayOut(p.ChildName)+"."+back))
		return
	}
	m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + " resumed in " + p.Worktree + left)
	m.tell(msg.Answer, cameBack(kind, p.ChildName, " "+where+", continuing its own conversation"+left+msg.Left.WayOut(p.ChildName)+"."+back))
}

// ---- the pane ----

func (f *agentFold) lostIdentity() string {
	if f.Left.Identity == "" {
		return ""
	}
	return "; w later brings it back" + tracking.Left{Identity: f.Left.Identity, Asks: f.Left.Asks, MayRun: f.Left.MayRun}.Words() + f.Left.WayOut(f.Left.Name)
}

func (f *agentFold) lostIdentityLine() string {
	if lost := f.lostIdentity(); lost != "" {
		return strings.TrimPrefix(lost, "; ") + ".\n\n"
	}
	return ""
}

// shipHint is the status-bar line for a P, pause or resume pane.
func (m *State) shipHint() string {
	f := m.fold
	if f == nil {
		return ""
	}
	p := f.Plan
	switch {
	case f.Mode == modeResume || f.Phase == foldWorking:
		return "Working on " + p.ChildName + "..."
	case f.Mode == modePause && p.InFolder:
		return "Pause " + p.ChildName + "? y/n (stops it and keeps its conversation; nothing is committed)" + f.lostIdentity()
	case f.Mode == modePause:
		return "Pause " + p.ChildName + "? y/n (commits its changes; the folder and branch stay)" + f.lostIdentity()
	case f.Phase == foldSumming && f.Mode == modeShip:
		return "Shipping " + p.ChildName + ": writing the pull request description... Esc cancels"
	case f.Phase != foldReady:
		return "Looking at " + p.ChildName + "... Esc cancels"
	}
	if f.Done != "" {
		return "Ship " + p.Branch + " stopped part-way (" + f.Done + "). y tries again, n closes"
	}
	return "Ship " + p.Branch + "? y/n (commits, pushes that branch, opens a pull request; e edits the message)"
}

// shipView draws the pane of P, pause and resume.
func (m *State) shipView() string {
	f := m.fold
	p := f.Plan
	var b strings.Builder
	switch f.Mode {
	case modeResume:
		b.WriteString("Resume " + p.ChildName + "\n\nStarting it again in " + homeShort(p.Worktree) + ", continuing its own conversation...\n")
		return b.String()
	case modePause:
		if p.InFolder {
			b.WriteString("Pause " + p.ChildName + "?\n\n")
			b.WriteString("Arbor stops the agent in tmux session " + common.CleanLine(p.Session, 40) + ", but only if it is still the one Arbor started. " +
				"Nothing is committed: it works in " + homeShort(p.Worktree) + ", which other agents may share.\n\n")
			b.WriteString("Its record and conversation are kept. w on it later starts it again in that folder, continuing the same conversation, with its extra flags.\n\n")
			b.WriteString(f.lostIdentityLine())
			if f.Phase == foldWorking {
				b.WriteString("Working...\n")
			} else {
				b.WriteString("y pauses   n cancels")
			}
			return b.String()
		}
		b.WriteString("Pause " + p.ChildName + "?\n\n")
		b.WriteString("Arbor commits what is uncommitted on " + p.Branch + " (message \"arbor: pause\"), then stops the agent in tmux session " +
			common.CleanLine(p.Session, 40) + ", but only if it is still the one Arbor started.\n\n")
		b.WriteString("Its worktree " + homeShort(p.Worktree) + " and the branch " + p.Branch + " stay exactly as they are (ignored files too). w on it later starts the agent again in that folder and continues the same conversation.\n\n")
		b.WriteString(f.lostIdentityLine())
		if f.Phase == foldWorking {
			b.WriteString("Working...\n")
		} else {
			b.WriteString("y pauses   n cancels")
		}
		return b.String()
	case modeRestartAll: // :restart draws its own pane (restartall.go); never shown here
	case modeFold, modeShip:
		// drawn below (a fold has its own view in agentfold.go)
	}
	b.WriteString("Ship " + p.ChildName + "\n\n")
	b.WriteString("Branch " + p.Branch + ", pull request against " + p.TargetBranch + "\n")
	if f.Facts == nil {
		b.WriteString("\nLooking at its changes...\n")
		return b.String()
	}
	fa := f.Facts
	if fa.Dirty > 0 {
		fmt.Fprintf(&b, "%d uncommitted files will be committed first.\n", fa.Dirty)
	} else {
		b.WriteString("Nothing is uncommitted.\n")
	}
	b.WriteString("\nCommit message and pull request description")
	switch {
	case f.Phase == foldPreparing || f.Phase == foldSumming:
		b.WriteString(":\n(being written...)\n")
	case f.Forked:
		b.WriteString(" (from a copy of its session; e edits):\n" + p.prTitle(f.Summary) + "\n\n" + f.Summary + "\n")
	case f.Tail:
		b.WriteString(" (from the end of its transcript, since " + common.CleanLine(f.NoFork, 200) + "; e edits):\n" + p.prTitle(f.Summary) + "\n\n" + f.Summary + "\n")
	default:
		b.WriteString(" (no summary was written: " + common.CleanLine(f.NoFork, 200) + "; e edits):\n" + p.prTitle(f.Summary) + "\n\n" + f.Summary + "\n")
	}
	b.WriteString("\n" + statLines(fa) + "\n")
	if f.Phase != foldReady {
		b.WriteString("Working...\n")
		return b.String()
	}
	b.WriteString("y commits any pending changes on " + p.Branch + ", pushes only that branch to origin (never forced) and opens a pull request against " + p.TargetBranch + "\n")
	b.WriteString("n cancels (nothing more changes)   e edits the message")
	return b.String()
}

// shipKey takes a key while a P, pause or resume pane is open.
func (m *State) shipKey(msg tea.KeyMsg) tea.Cmd {
	f := m.fold
	key := msg.String()
	if f.Mode == modeResume || f.Phase == foldWorking {
		m.host.SetNotice("Still working on " + f.Plan.ChildName)
		return nil
	}
	if key == "n" || key == "esc" {
		name, done := f.Plan.ChildName, f.Done
		m.closeFold()
		if done != "" { // a ship that stopped part-way: say what it did
			m.host.SetNotice("Closed; nothing more was changed for " + name + ". Already done: " + done)
			return nil
		}
		m.host.SetNotice("Nothing was changed for " + name)
		return nil
	}
	if f.Phase != foldReady {
		return nil
	}
	switch {
	case f.Mode == modePause && key == "y":
		pid := f.Plan.PID
		if n := m.host.Tree().Get(f.Plan.ChildID); n != nil {
			pid = pauseProcessPID(n)
		}
		if why := m.pauseBackgroundWhy(f.Plan.ChildName, pid); why != "" {
			m.closeFold()
			m.host.SetNotice(why)
			return nil
		}
		if why := m.pauseIdleWhy(f.Plan); why != "" {
			m.closeFold()
			m.refuse(notPausedNamed(f.Plan.ChildName, why))
			return nil
		}
		return m.pauseRun()
	case f.Mode == modeShip && key == "e":
		id, project := f.Plan.ChildID, f.Plan.Project
		return m.host.EditText(f.Summary, func(text string, err error) tea.Msg {
			return SummaryEditedMsg{NodeID: id, Project: project, Text: text, Err: err}
		})
	case f.Mode == modeShip && key == "y":
		return m.shipRun()
	}
	return nil
}

// shipRun is y on P: commit what is pending, push the branch, open the pull
// request. Each step stops the rest, and the message says how far it got.
func (m *State) shipRun() tea.Cmd {
	f := m.fold
	g, err := m.foldGit()
	if err != nil {
		m.host.SetNotice(err.Error())
		return nil
	}
	p, summary := f.Plan, f.Summary
	f.Phase = foldWorking
	m.host.SetNotice("Committing, pushing " + p.Branch + " and opening a pull request...")
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), foldTimeout)
		defer cancel()
		out := shipDoneMsg{NodeID: p.ChildID, Project: p.Project}
		if on, err := claudecode.CurrentBranch(ctx, p.Worktree); err != nil || on != p.Branch {
			out.Err = errors.New("the worktree is not on " + p.Branch)
			return out
		}
		c, err := g.CommitAll(ctx, p.Worktree, p.commitMessage(summary))
		if err != nil {
			out.Err = err
			return out
		}
		out.Commit, out.Committed = c.Commit, c.Changed
		out.Pushed, out.URL, out.Err = pushAndPR(ctx, g, p.Worktree, p.Branch, p.TargetBranch, p.prTitle(summary), summary)
		return out
	}
}

func (m *State) handleShipDone(msg shipDoneMsg) {
	f := m.foldOf(msg.NodeID)
	if f == nil || f.Mode != modeShip {
		return
	}
	p := f.Plan
	committed := "Nothing was uncommitted"
	if msg.Committed {
		committed = "Its changes were committed on " + p.Branch + " (" + shortID(msg.Commit) + ")"
	}
	if msg.Err == nil {
		m.fold = nil
		m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + ": " + p.Branch + " pushed, pull request opened")
		m.host.SetNotice("Pull request opened: " + msg.URL + " (" + committed + "; the agent, worktree and branch stay)")
		return
	}
	err := msg.Err
	switch {
	case !msg.Pushed && strings.Contains(err.Error(), "no remote named"):
		m.stopAfterCommit(p, committed+". There is no remote named origin, so nothing was pushed")
	case msg.Pushed && errors.Is(err, gitwork.ErrNoGH):
		m.stopAfterCommit(p, committed+" and pushed. The gh command is not installed, so no pull request was opened")
	case msg.Pushed && noGHLogin(err):
		m.stopAfterCommit(p, committed+" and pushed. gh is not logged in (run gh auth login), so no pull request was opened")
	case msg.Pushed && errors.Is(err, errNotGitHub):
		// Done: the branch is on origin, and no retry can open a pull request.
		m.stopAfterCommit(p, committed+". Pushed "+p.Branch+" to origin; origin is not on GitHub, so no pull request was opened")
	default:
		// Something else (a failed commit, a rejected push, a gh error): the
		// pane stays so y can try again; a retry commits nothing twice. What
		// already happened is kept, so the question and n never say nothing
		// was changed.
		f.Phase = foldReady
		step := "Not shipped"
		switch {
		case msg.Pushed:
			step = "Pushed, but no pull request"
			f.Done = p.Branch + " was pushed"
			if msg.Committed {
				f.Done = "committed " + shortID(msg.Commit) + " and pushed " + p.Branch
			}
		case msg.Committed:
			f.Done = "committed " + shortID(msg.Commit) + " on " + p.Branch
		}
		m.host.SetNotice(step + ": " + common.CleanLine(err.Error(), 160) + ". " + committed + ". y tries again, n cancels")
	}
}

// stopAfterCommit closes the pane with the plain-words result.
func (m *State) stopAfterCommit(p foldPlan, text string) {
	m.fold = nil
	m.host.LogEvent("Agent " + common.Quoted(p.ChildName) + ": ship stopped (" + text + ")")
	m.host.SetNotice(text)
}

// noGHLogin reports whether gh's error says nobody is logged in.
func noGHLogin(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "gh auth login") || strings.Contains(s, "not logged in") || strings.Contains(s, "authentication")
}
