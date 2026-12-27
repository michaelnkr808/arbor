// Package agentops is what the one screen runs on an agent: branching it into
// a new worktree (b), folding a branch back into its parent (u), shipping it
// (P), pausing and resuming it (w), deleting it (d), restoring the agents a
// restart stopped, and the Claude Code and Codex sessions that show up as
// agent nodes. It also picks the model that writes a summary (the Fold role,
// or the selected provider).
//
// The idea in plain words: one State holds what these actions remember (the
// open fold, ship or delete question, the restore in progress). The shell
// (internal/app) owns a State and gives it messages and keys; the State asks
// the shell for the few things it cannot know itself (the tree and its
// cursor, the settings, the Agents view's sessions, the daily log) through
// the small Host interface in host.go. This package never imports
// internal/app or another view.
package agentops

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// State is everything the agentops engine (agent nodes: folds, ship, pause, restart, delete, restore) keeps. The shell calls Start
// once; until then the State has no Host and must not be used.
type State struct {
	host Host

	leavesByHand bool

	// Factory builds the llm.Provider a summary or a review runs on; tests swap it.
	Factory ProviderFactory

	// ProgramMissing says why the program of a kind can't start an agent on
	// this machine (it is not installed), "" when it can or when nil: R leaves
	// out the records of a program that is missing.
	ProgramMissing func(programs.Kind) string

	StartAgainRefusal func(*tree.Node) string

	StartUnderWay func() bool

	// stopNode is the agent node s asked "stop it? y/n" about, "" when no
	// question is open (see agents.go). stopName is how the question names it,
	// and stopProject is the project whose tree holds it: the question is
	// answered there (FlowProject).
	stopNode    string
	stopName    string
	stopProject string

	// foldTold is a fold whose cleanup ended while the summary was still on
	// its way to the parent: its result line waits for the send (agentfold.go).
	foldTold *foldOutcome
	foldLine foldLine // the last fold result line, put back by a foldNoticeMsg
	// stopOutside makes that question the stronger one for an agent Arbor did
	// not start (outside.go).
	stopOutside bool
	// stopPID and stopStart are the process the stronger question was asked
	// about; y signals only that pair.
	stopPID   int
	stopStart string
	// agentDel is the "Delete <agent>? y/n" question of d on an agent (see
	// deleteagent.go), nil when it is not open. It shares stopNode and the
	// stop question's prompt and key path.
	agentDel *agentDelete
	endedAsk *endedAsk
	endedRun *endedRun
	// AgentBranchHook is where b on an agent goes: the Agents view asks what
	// the branch should do first.
	AgentBranchHook func(parent *tree.Node) tea.Cmd

	// fold is the fold of an agent branch that is open (agentfold.go), nil
	// when none.
	fold  *agentFold
	asked *Answer
	// The fold and confirm panes scroll (Shift+Up and Shift+Down): the offset,
	// the largest offset the last draw allowed, and the pane it belongs to (a
	// new pane starts at the top).
	paneScroll, paneMax int
	paneScrollFor       any

	// restoreAsk holds the agents the "Restore N agents? y/n" question of R is
	// about, in every project (restore.go), nil when it is not open.
	// restoreSkipped says which stopped agents R did not offer because their
	// project is held elsewhere.
	restoreAsk     []restoreRef
	restoreSkipped string
	// restoreWait is when an R pressed before Arbor could tell which agents a
	// restart stopped stops waiting for that (restore.go); zero when no R
	// waits.
	restoreWait time.Time

	restoreStart bool
}

// Book is what the agentops engine remembers, in memory only, about the agent
// nodes of one project. Node ids are positions in one project's tree ("1.3")
// and repeat across projects, so each project has its own Book (the shell
// keeps one per project and hands it out through Host.Book): every engine
// that works on a project's tree, the open project's and the poll's for
// each project, reads and writes that project's Book.
type Book struct {
	// restoring is the nodes whose restore is running (restore.go).
	restoring map[string]bool
	// restoreClaims gives back each running restore's claim on its
	// conversation (Host.ClaimRestore), by conversation id, once its result is
	// recorded.
	restoreClaims map[string]func()
	// startClaims gives back the start claim (startclaim.go) of each resume
	// or restart under way, by its key, once its answer is recorded.
	startClaims map[string]func()
	// starts is each w resume under way, by its claim's key: what the way
	// out of Arbor finishes and records (startclaim.go startJob).
	starts     map[string]*startJob
	seenAlive  map[string]bool   // node id -> seen listed this run
	seenServer map[string]string // node id -> the tmux server when it was last seen (only when tmux answered)
	// stopping is the agent nodes p is stopping the way :restart does
	// (restartall.go), until the stop's answer comes back.
	stopping map[string]bool
	// pausedAt is when this window recorded each node's pause (w, or a
	// :restart's stop): a poll that began before it can still list the
	// process just stopped (agents.go syncRecord).
	pausedAt map[string]time.Time
	// startedUnder is the paused nodes this window started again since their
	// pause (w, :restart) by a start whose error does not prove that nothing
	// of it runs (tmuxdesk.StartedNothing): a later listing under such a
	// record's name is that start's process, which the record follows. A
	// listing under a paused name Arbor did not start is never taken for the
	// agent.
	startedUnder map[string]bool
	// ownStart is the pane and pid this window started a record's agent in
	// (a w, :restart or R of a program that binds by its row key): until a
	// poll lists that pane, the record is what Arbor started, as justStarted
	// says for a Claude agent.
	ownStart map[string]string
	// syncs counts the polls this run whose list the project's nodes were
	// matched to (SyncClaudeNodes): R waits for enough of them to tell which
	// agents a restart stopped (restore.go restoreEarly).
	syncs int
	// legacyWaits counts, by node id, the polls in a row that a record of an
	// earlier build (no start time) waited on a live pid that no listing was
	// bound to (agents.go syncRecord).
	legacyWaits    map[string]int
	unprovenWaits  map[string]int
	unprovenMissed map[string]int
	declined       map[string]bool
	// threads counts, by node id, the conversations the last poll saw in the
	// worktree of an agent whose program is known by its own files
	// (conversation.go learnConversation).
	threads map[string]int
	// reportsJudged keeps, by node id, the time of the newest report the
	// last poll judged (conversation.go learnReported) and when, so Codex's
	// files are read again only when another report comes, or, for one whose
	// conversation had no file, every codexcli.LookAgain.
	reportsJudged map[string]judgedReport
	cut           cutBook
	stops         stopBook
	goneOnce      map[string]string
	bound         map[string]boundAgent
}

type judgedReport struct {
	at, looked time.Time
	found      bool
}

type boundAgent struct {
	node, key, conv, pane string
	proc                  tracking.Proc
	left                  time.Time
}

// forget drops what the Book remembers about nodes that are gone.
func (b *Book) forget(gone map[string]bool) {
	for id := range gone {
		delete(b.restoring, id)
		delete(b.seenAlive, id)
		delete(b.seenServer, id)
		delete(b.stopping, id)
		delete(b.legacyWaits, id)
		delete(b.declined, id)
		delete(b.threads, id)
		delete(b.reportsJudged, id)
		delete(b.pausedAt, id)
		delete(b.startedUnder, id)
		delete(b.ownStart, id)
		delete(b.stops.cut, id)
		delete(b.goneOnce, id)
	}
}

// KeepSeen holds what this run saw of the agents ids (seen running, and on
// which tmux server) through a forget of those nodes, and put gives it back.
// A node another window started again as a new conversation of the same
// agent (its :close) is gone from this window's tree as a node, yet this run
// saw that agent running as surely as the window that closed it did: both
// then judge its new conversation's end alike.
func (b *Book) KeepSeen(ids map[string]bool) (put func()) {
	alive, server := map[string]bool{}, map[string]string{}
	for id := range ids {
		if b.seenAlive[id] {
			alive[id] = true
		}
		if s, ok := b.seenServer[id]; ok {
			server[id] = s
		}
	}
	return func() {
		for id := range alive {
			if b.seenAlive == nil {
				b.seenAlive = map[string]bool{}
			}
			b.seenAlive[id] = true
		}
		for id, s := range server {
			if b.seenServer == nil {
				b.seenServer = map[string]string{}
			}
			b.seenServer[id] = s
		}
	}
}

// Busy reports whether a restore or a stop is still running in the project:
// its answer must find this Book.
func (b *Book) Busy() bool {
	return len(b.restoring) > 0 || len(b.stopping) > 0 || len(b.startClaims) > 0
}

// ---- which project a flow belongs to ----
//
// The engine of the keys works on one project at a time: the shell points its
// Host at the project of the agent a key is about, of the question or pane
// that is answered, or of the answer that came back (MsgProject), and the
// engine's flows remember their project (a pane's plan, the question's node,
// every answer's Project). So a flow in one project goes on whatever the owner
// does in another, and no project is opened for it.

// FlowProject is the project of the open question or pane about one agent
// (stop, delete, fold, ship, pause or resume): its keys and its prompt are
// answered there. "" when none is open, or the open pane is :restart's, which
// spans projects (each of its steps names its own).
func (m *State) FlowProject() string {
	switch {
	case m.stopNode != "":
		return m.stopProject
	case m.endedAsk != nil:
		return m.endedAsk.project
	case m.fold != nil && m.fold.Restart == nil:
		return m.fold.Plan.Project
	}
	return ""
}

// Holds reports whether the open question or pane is about an agent of
// project id, or a :restart run still has an agent of it to restart: the
// shell keeps that project's records meanwhile (even when the project leaves
// the list), so their answers find them.
func (m *State) Holds(id string) bool {
	if id != "" && m.FlowProject() == id {
		return true
	}
	if f := m.fold; f != nil && f.Restart != nil {
		for _, it := range f.Restart.Items[min(f.Restart.Next, len(f.Restart.Items)):] {
			if it.ProjectID == id {
				return true
			}
		}
	}
	return false
}

// book is the Book of the project the State's Host is about.
func (m *State) book() *Book { return m.host.Book() }

// Start gives the State its Host and sets up the fields that need more than a
// zero value. The shell calls it once, in New.
func (m *State) Start(h Host) {
	m.host = h
	m.Factory = NewProvider
}

// Update handles the messages that belong to the agentops engine: folds, ship, pause,
// restart, delete, stopping an outside agent and restoring. Each case is
// explicit so these messages never depend on falling through to code
// elsewhere. The bool is false for any other message.
func (m *State) Update(msg tea.Msg) (tea.Cmd, bool) {
	if p := MsgProject(msg); p != "" && p != m.host.Project().ID {
		return nil, true // an answer is only recorded in its own project (the shell points the Host there)
	}
	switch msg := msg.(type) {
	case SummaryEditedMsg: // the editor closed on an agent fold's summary
		m.handleFoldSummaryEdited(msg)
		return nil, true
	case foldPreparedMsg: // an agent fold: the commit and the look (agentfold.go)
		return m.handleFoldPrepared(msg), true
	case foldSummaryMsg:
		m.handleFoldSummary(msg)
		return nil, true
	case foldMergedMsg:
		return m.handleFoldMerged(msg), true
	case foldSentMsg:
		return m.handleFoldSent(msg), true
	case foldCleanedMsg:
		m.handleFoldCleaned(msg)
		return nil, true
	case foldNoticeMsg: // a fold's result line, again after the Agents view's own (agentfold.go)
		m.handleFoldNotice(msg)
		return nil, true
	case foldWatchMsg: // the poll's look at asked folds: did the parent merge? (foldfinish.go)
		m.handleFoldWatch(msg)
		return nil, true
	case foldPRMsg:
		m.handleFoldPR(msg)
		return nil, true
	case shipDoneMsg: // P: commit, push, pull request (ship.go)
		m.handleShipDone(msg)
		return nil, true
	case pauseDoneMsg:
		m.handlePauseDone(msg)
		return nil, true
	case restartStepMsg: // :restart, one agent at a time (restartall.go)
		return m.handleRestartStep(msg), true
	case restartNextMsg: // :restart goes on in the next agent's project (restartall_projects.go)
		return m.handleRestartNext(msg), true
	case stopOneMsg: // one agent stopped the way :restart stops it (restartall.go)
		m.handleStopOne(msg)
		return nil, true
	case deleteDoneMsg: // d on an agent: its process is over (deleteagent.go)
		return m.handleDeleteDone(msg), true
	case unseenCheckMsg:
		m.handleUnseenCheck(msg)
		return nil, true
	case foundCheckMsg:
		m.handleFoundCheck(msg)
		return nil, true
	case outsideStopMsg: // w on an agent Arbor did not start (outside.go)
		m.handleOutsideStop(msg)
		return nil, true
	case outsideResumeMsg:
		m.handleOutsideResume(msg)
		return nil, true
	case resumeDoneMsg:
		m.handleResumeDone(msg)
		return nil, true
	case restoreDoneMsg: // R or w on an agent stopped by a restart (restore.go)
		return m.handleRestoreDone(msg), true
	case restoreWatchedMsg: // the watch of a fresh start a restore made (restore.go)
		return m.handleRestoreWatched(msg), true
	}
	return nil, false
}

// ForgetNodes drops what the State remembers about nodes of its Host's
// project that are gone, or whose id now names another agent: the shell
// reloaded the tree because another Arbor window changed it
// (internal/app/projectlock.go). A question about such a node (stop, delete,
// restore) closes, an open fold or ship pane
// about it closes and stops what it still runs, and a :restart forgets its
// node (its step then has no record to update). It returns what it closed, in
// a few words, "" when nothing was open.
func (m *State) ForgetNodes(gone map[string]bool) string {
	closed := ""
	proj := m.host.Project().ID
	if m.stopNode != "" && m.stopProject == proj && gone[m.stopNode] {
		m.stopNode, m.stopName, m.stopOutside, m.agentDel, m.stopProject = "", "", false, nil, ""
		closed = "the question about that agent"
	}
	if m.ForgetAsked(proj, gone) {
		closed = "the restore question"
	}
	m.book().forget(gone)
	if f := m.fold; f != nil {
		if f.Restart != nil {
			for i := range f.Restart.Items {
				if f.Restart.Items[i].ProjectID == proj && gone[f.Restart.Items[i].NodeID] {
					f.Restart.Items[i].NodeID = ""
				}
			}
		} else if f.Plan.Project == proj && (gone[f.Plan.ChildID] || f.Plan.ParentID != "" && gone[f.Plan.ParentID]) {
			m.closeFold()
			closed = "the pane about that agent"
		}
	}
	return closed
}

// ForgetAsked closes R's question when an agent of project it asked about is
// among gone (the count it asked about is not the count any more). It reports
// whether the question closed. The shell calls it for a project that is not
// open when that project's tree was reloaded.
func (m *State) ForgetAsked(project string, gone map[string]bool) bool {
	for _, r := range m.restoreAsk {
		if r.Project == project && gone[r.NodeID] {
			m.restoreAsk = nil
			return true
		}
	}
	return false
}

// RightPane draws the open agent fold's pane (Shift+Up and Shift+Down scroll
// it), or "" when no fold is open.
func (m *State) RightPane(width, height int) string {
	if m.fold != nil {
		return m.scrollingPane(m.fold, m.AgentFoldView(), width, height)
	}
	return ""
}

// scrollingPane draws a fold or confirm pane that Shift+Up and Shift+Down
// scroll. A pane that is not the one scrolled before starts at the top.
func (m *State) scrollingPane(which any, text string, width, height int) string {
	if m.paneScrollFor != which {
		m.paneScrollFor, m.paneScroll = which, 0
	}
	out, maxOffset := ui.WrapPaneAt(text, width, height, m.paneScroll)
	m.paneMax = maxOffset
	m.paneScroll = min(m.paneScroll, maxOffset)
	return out
}

// ScrollPane scrolls the open fold or confirm pane by lines (negative is up).
// It reports whether a pane is open, which then takes the scroll.
func (m *State) ScrollPane(lines int) bool {
	if m.fold == nil {
		return false
	}
	m.paneScroll = min(max(m.paneScroll+lines, 0), m.paneMax)
	return true
}
