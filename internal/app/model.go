// Package app is Arbor's Bubbletea program. Model holds all the state, Update
// reacts to events (key presses, window resizes, timer ticks) and View turns
// the state into the text drawn on screen.
package app

import (
	"context"
	"reflect"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Model is the whole application state. Its methods use pointer receivers
// (*Model) so changes they make to the fields stick instead of affecting a copy.
// Bubbletea calls Init once, then calls Update for every event and View after
// each Update.
//
// The fields are of two kinds. The ones written out below are the shell's own,
// shared by every view. Each view group's fields live in one struct declared in
// that group's host_*.go file, and are embedded at the end: Go lets code write
// m.agents instead of m.agentsFields.agents, so nothing that uses them had to
// change. A group that moves out edits its own struct, never this one.
type Model struct {
	// The header of an open branch question scrolls (promptHeaderPane): the
	// offset, the largest offset the last draw allowed, and the header it is for.
	headerScroll, headerMax int
	headerFor               string

	// projectStore is the open project's store: its tree (m.tree), the session
	// file it is saved to (m.savePath) and what that file held when this
	// window last read or wrote it (m.disk). stores holds every listed
	// project's, the open one's included (stores.go).
	*projectStore
	stores  map[string]*projectStore
	saveErr error // set if saving on quit failed
	// hold is the open project's lock, held for one message at a time
	// (projectlock.go).
	hold projectHold
	// budget is when the waits for project locks of the message being handled
	// run out (Update sets it): the waits of several projects never add up.
	budget time.Time
	// The poll's sync of the projects that are not open waits until Update
	// has given the open project's lock back (syncAll, syncOthers):
	// syncPending says one is due, for the poll that began at syncAt, with
	// the agents filed by project in syncEntries.
	syncPending bool
	syncAt      time.Time
	// restoreFrom is where the owner was (restoreSpot) when an R began to
	// wait for the agents to be read (restore_wait.go).
	restoreFrom string

	restoreKeySeq int
	syncEntries   map[string][]agentops.AgentEntry
	prunesLater   bool
	eventsPruned  bool
	// track is the agent-tracking index (internal/tracking) and the switch
	// that puts the lookups on it (tracking.go).
	track trackState
	// keysAt is the store the engine of the keys (tv) works on while it
	// handles a key, a question or an answer about an agent of a project that
	// is not open (keysIn, stores.go); nil the rest of the time, when it works
	// on the open project's. No project is opened for it.
	keysAt *projectStore

	cursorID string // ID of the node the tree cursor is on; the row is worked out from it
	notice   string
	// flowNote is what the last answer of a flow said (a fold, pause, delete,
	// :restart step, :close step ...: flowAnswer), kept until the next key.
	// Flows run while the owner moves around, so their result or refusal is
	// shown wherever the cursor is, even when a later message cleared the
	// notice (statusMessage).
	flowNote   string
	spinner    spinner.Model
	saveNotice string // last save error; stays until a save succeeds

	frame                  string
	frameFresh, frameReuse bool
	frameDraws             int
	spinTicking            bool
	lastClickAt            time.Time
	lastClickLayout        string
	lastClickActed         bool
	homeSpots              []ui.HomeSpot
	homeKeysRow            int

	// Projects and views (see projects.go and views.go). New sets ws, the
	// Arbor home, and it is never nil after that.
	ws         *workspace.Workspace
	project    workspace.Project // the open project
	userHome   string            // the user's home folder, to show paths as ~
	switcher   *switcher         // non-nil while the project switcher is open
	helpOpen   bool              // the "?" key list is showing (hints.go)
	helpScroll int               // its first line, when the list is longer than the window
	// sessionOverride is true when started with -session; switching is off.
	sessionOverride bool
	// startNotice holds notes from startup. It stays until the bottom line has
	// shown it and the user has pressed a key.
	startNotice string
	startShown  bool
	view        common.ViewKind // which view the left pane shows

	logNotice string // last log write error; stays until a write succeeds

	// Vim mode (see motions.go and cmdline.go): the keys typed so far, and the
	// "/" or ":" line while one is open.
	motion motionState
	line   lineEdit

	// replyWait holds what is typed while r looks at the agent's screen,
	// for the reply box (keyburst.go).
	replyWait replyWaitState
	// replyHeld drops what is typed right behind an r that was refused at
	// once (keyburst.go).
	replyHeld replyHeldState
	// notesAlso is what was said while keys are held after a diff went away,
	// kept in front of the hold's line (notesHoldLine).
	notesAlso  string
	notesShown string // the line notesHoldLine last put there
	gate       answerGateState
	keyClock   func() time.Time // the clock of replyHeld; nil is the real one (tests set it)
	// burstGroup holds the key messages of one read while it is counted
	// (keyburst.go).
	burstGroup burstGroupState
	lineHeld   lineHeldState
	pasteEsc   pasteEscState
	// letterHold turns on the hold of a lone letter (keyburst.go loneHeld).
	// Init sets it: only the real program reads keys from a terminal.
	letterHold bool

	nameWarnShown bool
	floatRows     int
	nameSuggested bool

	keyPasted  bool
	pasteUntil time.Time
	// askWait holds the keys typed while Enter reads a request's details
	// (keyburst.go).
	askWait askWaitState

	width, height int // whole terminal size; zero until the first WindowSizeMsg

	// one is the one screen's own memory (onescreen.go).
	one oneState

	sweep sweepState // the tmux sweep: the automatic pass and the :sweep panel (sweep.go)
	// setupMoves carries out arbor setup's pending moves (setupmoves.go).
	setupMoves setupMovesState
	// autopilot is :autopilot: one agent owns the work while the owner is away (autopilot.go).
	autopilot autopilotState
	// closing is :close on an agent (close.go), leadKeep the leads' stale
	// brief nudge and flags (leadkeep.go), and leadSendFn the checked typing
	// path tests put in place of the desk's (leadSend).
	closing  closeState
	closeAll *closeBatch // :close on a project's heading (close_project.go)
	pauseAll *pauseBatch // w on a project's heading (pause_project.go)
	// pauseQuitWarn says which agent's pause record could not be saved as
	// Arbor quit (pauseShutdown), "" when none.
	pauseQuitWarn string
	// startQuitWarn says which w resume could not be finished and recorded
	// on the way out (resume_quit.go); kept like pauseQuitWarn.
	startQuitWarn  string
	startsShutDown bool // startsShutdown ran: a second Shutdown does not wait again
	quitFiled      map[quitText]string
	quitWhy        map[quitText]string
	quitFiledLast  bool
	unsentLeft     []workspace.UnsentLeft
	quitTextsWarn  string
	quitAsk        bool         // q asks first while closes are under way (close_quit.go)
	quitForPause   bool         // that question was asked about a project's pause (pause_project.go)
	quitForNotes   bool         // that question was asked about unsent diff notes only (close_quit.go)
	quitRun        *pauseBatch  // that run (a pause or a bring-back), for its words once it is over too
	claimKeeper    *closeKeeper // renews this window's close claims (close_keeper.go)
	leadKeep       leadKeepState
	leadUndriven   string
	leadSendFn     func(ctx context.Context, t autopilot.Target, text string) error
	// outside is Codex as the outside check: the auto review of the pull
	// requests the autopilot opens, and the daily read of the
	// leads' decisions logs (outsidecheck.go).
	outside outsideState

	// home is Home's and the Guide's own memory (home.go).
	home homePanelState

	// One struct of fields per view group, each declared in its own file.
	homeFields                   // host_home.go: the usage figures
	agentsFields                 // host_agents.go: the Agents view, desk, notify, history
	wait           waitingState  // waiting.go: the status note and the jump request
	treeFields                   // host_tree.go: the agentops engine (folds, ship, pause, restart, delete, restore)
	settingsFields               // host_settings.go: the settings and the Settings page
	reviewFields                 // host_review.go: the review action
	machinesFields               // host_machines.go: the other computers' agents
	inboxFields                  // inbox.go: the inbox, the second main view
	pipe           pipelineState // pipeline.go: the Pipeline page
	search         searchState
	own            ownCmdState // owncmds.go: the person's own palette commands

	remoteActFields
}

// Home is where a model runs: the Arbor home, the open project in it, and
// the user's own home folder, used to show paths as "~/...". Workspace is
// required. Other Arbor windows may have the same project open: each change
// is made and saved under the project's lock (projectlock.go).
type Home struct {
	Workspace *workspace.Workspace
	Project   workspace.Project
	UserHome  string
}

// New builds the model for an open project of an Arbor home, with the
// settings already loaded from settingsPath. The tree is saved to savePath,
// after each change and on quit.
func New(m *tree.Manager, savePath string, home Home, settings keys.Settings, settingsPath string) *Model {
	model := &Model{spinner: spinner.New(spinner.WithSpinner(spinner.MiniDot))}
	model.projectStore = model.newStore(home.Project, m, savePath, nil) // m was read from the file: every node of it was saved
	model.treeNew()                                                     // the agentops engine: its Host and provider factory
	model.agentsNew()                                                   // the agent listeners
	model.refreshTree()                                                 // the file as it is now: its mark, and anything saved since m was read (projectlock.go)
	model.pointCursorAt(m.State().ActiveNodeID)                         // unfolds what hides the active node
	model.openHome(home)
	model.loadStores() // every other listed project's saved tree (stores.go)
	model.openSettings(settings, settingsPath)
	return model
}

// SaveErr returns the error from saving on quit, if there was one.
func (m *Model) SaveErr() error { return m.saveErr }

// Init runs once at startup.
func (m *Model) Init() tea.Cmd {
	m.unsentStart()
	m.letterHold = true // keys come from a terminal read from now on (keyburst.go loneHeld)
	// tea.Batch runs several commands side by side. The first one is the
	// first poll of Claude Code's session list (nil when claude is off).
	return tea.Batch(m.agentsStart(), m.settingsStart(), m.themeSync(), m.waitStart(), m.spinnerSync(), m.logoStart())
}

// Update is the heart of a Bubbletea program: it receives one message (tea.Msg)
// describing what happened, changes the model, and may return a command
// (tea.Cmd), which is a function Bubbletea runs in the background and whose
// result comes back later as another message.
//
// Every message that may read or change the tree is handled under the open
// project's lock, from the tree as it is on disk (projectlock.go): a change
// and its save are one step no other Arbor window gets between. Without the
// lock a key or a poll is handled as "held elsewhere" (it changes nothing),
// and any other message waits and comes back.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	wake, taken := m.lightsUpdate(msg)
	if taken {
		return m, wake
	}
	if cmd, quiet := m.quietUpdate(msg); quiet {
		m.frameReuse = m.frameFresh && wake == nil
		return m, tea.Batch(cmd, wake)
	}
	m.frameFresh, m.frameReuse = false, false
	model, cmd := m.updateAll(msg)
	m.agents.SettleCursor(m.anyHolds(keepsCursor))
	if m.replyHeld.on { // "r did nothing" stays on the bottom line while it lasts (keyburst.go)
		m.notice = m.replyHeldNotice()
	} else {
		m.notesHoldLine()
	}
	lights := m.lightsSync()
	m.frameFresh = false
	return model, tea.Batch(cmd, wake, lights, m.replyHeldTick(), m.spinnerSync(), m.logoSizeKick(msg))
}

// notesHoldLine keeps the hold's line on the bottom line while keys are held
// after a diff that had them went away (agentsview/diff_notes.go), said until
// Esc. Something else said meanwhile (an agent finished, an offer was
// dropped) is not covered: it is kept in front of a short form of the hold's
// line until something else is said.
func (m *Model) notesHoldLine() {
	hold := m.agents.NotesHoldNotice()
	if hold == "" {
		m.notesAlso, m.notesShown = "", ""
		return
	}
	switch now := m.notice; {
	case now == m.notesShown || now == "" || strings.HasPrefix(now, m.agents.NotesHoldWhy()):
		// nothing new said: what this put there, or the hold's own line
	default:
		m.notesAlso = now
	}
	m.notice = hold
	if m.notesAlso != "" {
		m.notice = m.notesAlso + " · " + notesHeldShort
	}
	m.notesShown = m.notice
}

// notesHeldShort is the hold's line after another message.
const notesHeldShort = "Keys held; Esc to use the list"

// updateAll is Update before the "r did nothing" state's line and tick.
func (m *Model) updateAll(msg tea.Msg) (tea.Model, tea.Cmd) {
	if !treeFreeMsg(msg) {
		m.trackStale() // the records or the listing may change now (tracking.go)
	}
	switch msg := msg.(type) {
	case burstFlushMsg: // the read a burst came in has ended: count it, then run it (keyburst.go)
		return m.burstFlush(msg)
	case lineHeldFlushMsg:
		return m.lineHeldFlush(msg)
	case replyHeldTickMsg: // nothing typed after an r that did nothing: the state ends (keyburst.go)
		m.replyHeldSilent(msg)
		return m, nil
	case tea.KeyMsg:
		m.one.arrivals++
		if m.settingsPageShowing() && m.keys != nil && m.keys.State != nil && m.keys.PasteTail(msg) {
			m.notice = settingsview.PasteTailNotice
			return m, nil
		}
		m.notePasted(msg)
		if m.askWaitTakes(msg) { // typed while a request's details are read (keyburst.go)
			return m, nil
		}
		if m.replyHeldTakes(msg) { // typed after an r that did nothing (keyburst.go)
			return m, nil
		}
		if m.pasteEscTakes(msg) {
			return m, nil
		}
		if taken, cmd := m.lineHeldTakes(msg); taken {
			return m, cmd
		}
		if taken, cmd := m.burstGroupTakes(msg); taken { // part of a burst's read (keyburst.go)
			return m, cmd
		}
		return m.updateKey(msg)
	}
	model, cmd := m.updateMsg(msg)
	m.endAnswerModeIfMoved()
	m.gateTrack(false)
	m.askWaitAfter(msg)
	return model, tea.Batch(cmd, m.replyWaitAfter(), m.pauseAllAfter(msg)) // a project's pause goes on once one ends (pause_project.go)
}

// updateMsg is Update for one message (a burst of keys comes here one key at
// a time, or as the text of a text box).
func (m *Model) updateMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	said := m.notice
	defer func() { m.keepFlowNote(msg, said) }()
	m.budget = time.Now().Add(projectLockWait)
	_, retry := msg.(heldRetryMsg) // the moment to try the waiting results again
	if retry {
		m.hold.ticking = false
	}
	m.hold.elsewhere = false
	if !retry && treeFreeMsg(msg) {
		return m.handle(msg)
	}
	if s, other := m.otherOf(msg); other { // a result of a project that is not open (stores.go)
		return m, m.updateOther(s, msg)
	}
	var cmds []tea.Cmd
	if retry {
		cmds = m.drainOthers() // the results that wait for projects that are not open
	}
	model, cmd := m.updateOpen(msg, retry)
	m.syncOthers() // a poll's sync of the other projects, now that the open one's lock is given back
	if poll, ok := msg.(agentsview.ClaudePollMsg); ok && !poll.ClaudeUnknown && m.keys.State != nil && m.keys.NotReady[keys.ClaudeCode] != "" {
		m.keys.RefreshReady()
	}
	switch msg.(type) {
	case agentsview.ClaudePollMsg, agentops.RestoreWaitMsg:
		// An R pressed before Arbor could tell which agents a restart stopped
		// asks now, once every project's nodes have met this poll, or once its
		// wait is over (agentops restore.go RestoreAfterLoad).
		cmds = append(cmds, m.restoreAfterLoad())
	}
	cmds = append(cmds, m.restoreAfterStart())
	return model, tea.Batch(append(cmds, cmd)...)
}

// flowAnswer reports whether a message is an answer of a flow that runs
// while the owner may be elsewhere: an answer of the agentops engine or a step
// of :close (msgProject), and the rest of :close's steps.
func flowAnswer(msg tea.Msg) bool {
	switch msg.(type) {
	case closeTypedMsg, closeGreetedMsg, closeTimeoutMsg, heldRetryMsg: // heldRetryMsg: answers that waited for a lock
		return true
	}
	return msgProject(msg) != ""
}

// keepFlowNote keeps what a flow's answer said (flowNote), when the message
// was one and its notice is new.
func (m *Model) keepFlowNote(msg tea.Msg, said string) {
	if flowAnswer(msg) && m.notice != "" && m.notice != said {
		m.flowNote = m.notice
	}
}

// updateOpen is Update under the open project's lock.
func (m *Model) updateOpen(msg tea.Msg, retry bool) (tea.Model, tea.Cmd) {
	got := m.lockOpen(m.lockWait(msg))
	// A switch inside the handling may move the lock or the "held elsewhere"
	// to the other project (enterProject); neither outlives the message.
	defer func() { m.unlockOpen(); m.hold.elsewhere = false }()
	if !got {
		switch {
		case retry:
			return m, m.retryTick()
		case !heldHandles(msg) && !m.breaksLine(msg):
			if cmd, step := m.tv.RefuseStep(msg, m.heldWhy()); step { // a step that has done nothing yet is skipped, not kept waiting
				return m, cmd
			}
			return m, m.waitForLock(msg)
		}
		m.hold.elsewhere = true
		return m.handle(msg)
	}
	// The results that waited go first, oldest first, then this message.
	cmds := m.drainWaiting()
	if !retry {
		_, cmd := m.handle(msg)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

// handle is Update for one message, with the lock settled. It only adds the
// queued notifications (notify.go) to whatever update decided to do.
func (m *Model) handle(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Opening an agent beside Arbor splits the window straight at the list's
	// share, so Arbor's pane changes size once and redraws once, not twice
	// (tmuxdesk SetShare). It needs the current share, which the list-width
	// keys and the saved setting change.
	m.agents.SetListShare(m.oneShare(), ui.OneMinListWidth)
	m.agents.SyncRemote()                // the other machines' latest rows, read from memory (host_machines.go)
	if _, ok := msg.(themeTickMsg); ok { // the once-a-second look at kitty's theme file (kittytheme.go)
		return m, m.themeTick()
	}
	if _, ok := msg.(waitTickMsg); ok { // the look for a jump request (waiting.go)
		return m, m.waitTick()
	}
	if msg, ok := msg.(logoLookMsg); ok {
		cmd := m.logoLooked(msg)
		return m, tea.Batch(cmd, m.themeSync())
	}
	if msg, ok := msg.(keysLookMsg); ok {
		return m, m.keysLooked(msg)
	}
	if msg, ok := msg.(logoSentMsg); ok {
		m.logoSentDone(msg)
		return m, m.themeSync()
	}
	before := m.onePanelID()
	if _, ok := msg.(tea.KeyMsg); ok {
		m.oneKeyArrived() // onescreen_panel.go
	}
	model, cmd := m.update(msg)
	m.agentsAfterPoll(msg)
	m.afterAnswer(msg)            // the Settings row "After an answer, go to the next agent that needs you" (onescreen_switch.go)
	dropped := m.answerAllGuard() // an offer to answer them all never waits under something else (answerall.go)
	m.waitingAfter(msg)
	m.oneSync()                 // forget what was drawn once a panel closes, widen or restore Arbor's pane (onescreen_panel.go)
	m.oneNoteCause(msg, before) // did the user bring up what is open now? (onescreen_panel.go)
	return model, tea.Batch(cmd, dropped, m.oneAdopt(), m.agentsAfterUpdate(), m.settingsAfterUpdate(), m.homeAfterUpdate(), m.themeSync(), m.keysWatchKick())
}

// update handles one message; see Update.
func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// A type switch: msg has type tea.Msg (any value), and each case below
	// runs for one concrete type, inside which msg has that type.
	switch msg := msg.(type) {
	case briefEditedMsg: // the editor closed on a project's brief (onescreen_detail.go)
		m.handleBriefEdited(msg)
		return m, nil
	case teamEditedMsg: // the editor closed on a project's team file (onescreen_team.go)
		m.handleTeamEdited(msg)
		return m, nil
	case oneSettleMsg: // the moment Arbor trusts its own size over tmux's signal is over (onescreen_panel.go)
		return m, m.oneSettle(msg)
	case updateLookedMsg, updateDoneMsg:
		return m, m.updateGot(msg)
	case remoteActDoneMsg:
		return m, m.remoteActDone(msg)
	case remoteCloseMsg:
		return m, m.remoteCloseRun(msg)
	case tea.WindowSizeMsg:
		m.agents.ShownPaneResized()
		if ignore, cmd := m.oneSizeMsgIgnored(msg); ignore {
			return m, cmd
		}
		changed := msg.Width != m.width || msg.Height != m.height
		m.width, m.height = msg.Width, msg.Height
		// tmux gives a shrinking window's width to Arbor's pane first, so the
		// list's share is asked for again (oneSync; a no-op when it already holds).
		// A size that is the one Arbor already has changes nothing, so there is
		// nothing to ask for (the sizes Arbor sends itself come back this way).
		if changed {
			m.one.sizedFor = ""
		}
		// No screen clear here: Bubbletea repaints everything when the size
		// changes, and a clear blanks the pane to black for a moment, which is
		// itself a flicker. What keeps the resizes few is that opening an agent
		// resizes Arbor's pane once (SetListShare below).
		if changed && m.agents.ShownPaneID() != "" {
			// The shown agent's pane may have gone (closed from another
			// window): look now, not at the next poll, so the list does not
			// stay drawn alone across the whole window meanwhile.
			return m, m.agents.PollNow()
		}
		return m, nil
	case spinner.TickMsg:
		return m, m.spinnerTick(msg)
	case tea.KeyMsg:
		model, cmd := m.handleKey(msg)
		// The key may have moved to another Claude session; read its output.
		// A project switch (a key) opens a new socket; make sure it is listened to.
		return model, tea.Batch(cmd, m.agentsAfterKey(), m.treeAfterKey(), m.settingsAfterKey())
	case tea.MouseMsg:
		// Mouse events stop here. They must never reach the text input or
		// change focus: the wheel scrolls the right pane, and a click comes
		// back as the key it stands for (mouse.go).
		return m, m.handleMouse(msg)
	case usageAutoMsg:
		m.handleUsageAuto(msg)
		return m, nil
	case usageProbeMsg: // a :usage turn ended (usage_probe.go)
		m.handleUsageProbe(msg)
		return m, nil
	case ownCmdMsg: // a person's own command ended (owncmds.go)
		return m, m.handleOwnCmd(msg)
	case sweepMsg: // a tmux sweep job ended (sweep.go)
		m.handleSweep(msg)
		return m, nil
	case setupMovesMsg: // a pass over arbor setup's pending moves ended (setupmoves.go)
		m.handleSetupMoves(msg)
		return m, nil
	case autopilotMsg: // an autopilot round, start or off ended (autopilot.go)
		return m, m.handleAutopilot(msg)
	case mcpSignInOpenedMsg:
		m.notice = msg.notice
		return m, nil
	default:
		// Every view owns the messages it started (a stream chunk, a poll
		// answer, a review result); the host_*.go files route them.
		if cmd, ok := m.updateViewMsg(msg); ok {
			return m, cmd
		}
	}
	// While the project switcher is open, only its text input gets messages
	// (the cursor blink); everything else is dropped until it closes.
	if m.switcherOpen() {
		if isInputMsg(msg) {
			return m, m.updateSwitcherInput(msg)
		}
		return m, nil
	}
	// Anything else (such as an input's cursor-blink timer) belongs to the
	// Agents view's text inputs, so pass it on.
	return m, m.agentsInputCmd(msg)
}

// updateViewMsg gives a message to the view that owns it. The bool is false
// when no view does. The views' messages are all different types, so the order
// here does not matter.
func (m *Model) updateViewMsg(msg tea.Msg) (tea.Cmd, bool) {
	if cmd, ok := m.tv.Update(msg); ok {
		return cmd, true
	}
	if cmd, ok := m.agentsUpdate(msg); ok {
		return cmd, true
	}
	if cmd, ok := m.homeUpdate(msg); ok {
		return cmd, true
	}
	if cmd, ok := m.settingsUpdate(msg); ok {
		return cmd, true
	}
	if cmd, ok := m.inboxUpdate(msg); ok { // a pull request or flags read ended (inbox.go)
		return cmd, true
	}
	if cmd, ok := m.pipelineUpdate(msg); ok { // a read of the Pipeline page's branches ended (pipeline.go)
		return cmd, true
	}
	if cmd, ok := m.searchUpdate(msg); ok {
		return cmd, true
	}
	if msg, ok := msg.(outsideReadMsg); ok { // a decisions-log read ended (outsidecheck.go)
		m.handleOutsideRead(msg)
		return nil, true
	}
	if msg, ok := msg.(closeLookedMsg); ok {
		return m.closeLooked(msg), true
	}
	if cmd, ok := m.closeUpdate(msg); ok { // a :close step or a leads read ended (close.go, leadkeep.go)
		return cmd, true
	}
	return m.reviewUpdate(msg)
}

// View draws the screen: the one screen with the status bar underneath.
func (m *Model) View() string {
	defer m.pasteEscDrawn()
	if m.frameReuse {
		m.frameReuse = false
		return m.frame
	}
	m.nameWarnShown = false
	m.pipe.lights.lit, m.pipe.lights.head = false, false
	m.fitPromptWidth()
	out := ui.ThemeBase(m.viewRaw(), m.width)
	m.nameWarnShown = m.nameQuestionOpen() && m.agents.NameQuestionWarning() != "" && ui.NamePromptFits(m.nameQuestionView(), m.width, m.height)
	m.gateDrawn()
	out = ui.DrawLogos(out)
	m.frame, m.frameFresh, m.pipe.lights.quick = out, true, false
	m.frameDraws++
	return out
}

func (m *Model) fitPromptWidth() {
	if !m.agents.PromptOpen() || m.agents.Prompt().Stage.IsQuestion() {
		return
	}
	p := m.agents.Prompt()
	in := &p.Input
	field := max(1, m.width-len([]rune(in.Prompt))-4)
	if p.Stage == agentsview.StageAgentName {
		in.Prompt = m.agents.AgentNameLabel()
		field = ui.NamePromptFieldWidth(m.width, in.Prompt)
	}
	if w := field; w != in.Width {
		in.Width = w
		in.SetCursor(in.Position())
	}
}

func lastRows(screen string, n int) string {
	lines := strings.Split(screen, "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}

func onWindow(screen string, width, height int) string {
	lines := strings.Split(screen, "\n")
	if height > 0 && len(lines) > height {
		lines = lines[len(lines)-height:]
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, max(0, width), "")
	}
	return strings.Join(lines, "\n")
}

func nameWarningIn(drawn, warning string) bool {
	squash := func(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), "") }
	return warning != "" && strings.Contains(squash(drawn), squash(warning))
}

// viewRaw is View before the theme's safety net (ui.ThemeBase) goes over it.
func (m *Model) viewRaw() string {
	screen := m.draw()
	if m.line.open() && len(m.line.tab.Matches) > 0 {
		rows := m.line.tab.Matches
		if m.line.dropped {
			rows = append(append([]string{}, rows...), lineDroppedRow)
		}
		return listAboveLastLine(screen, rows, m.width)
	}
	if m.line.open() && m.line.kind == common.LineCommand {
		// the palette: the commands that fit what is typed (palette.go)
		if rows := m.paletteRows(m.line.text); len(rows) > 0 {
			return listAboveLastLine(screen, rows, m.width)
		}
	}
	return screen
}

// listAboveLastLine writes the rows over the bottom rows of the screen, just
// above its last line (the open prompt). It is how Tab completion shows its
// matches next to the input without a layout of its own.
func listAboveLastLine(screen string, rows []string, width int) string {
	lines := strings.Split(screen, "\n")
	if len(lines) <= len(rows) {
		return screen
	}
	last := len(lines) - 1
	for i, row := range rows {
		text := ansi.Truncate("  "+row, width, "…")
		pad := strings.Repeat(" ", max(0, width-ansi.StringWidth(text)))
		lines[last-len(rows)+i] = ui.ThemeOn(ui.ThemeDim).Render(text + pad)
	}
	return strings.Join(lines, "\n")
}

// draw is the whole screen for the current state; View adds the Tab matches.
func (m *Model) draw() string {
	if m.width == 0 {
		return "Loading..."
	}
	if m.pageOpen() { // Home and every place it opens take the whole window (page.go)
		return m.pageDraw()
	}
	if screen, ok := m.agentsOverlay(); ok {
		if m.agents.PickerCameBack() {
			m.oneMarkDrawn()
		}
		return screen
	}
	if screen, ok := m.reviewOverlay(); ok {
		return screen
	}
	if m.oneShowing() || m.oneOverlayView() { // the one screen replaces the Agents view's two panes (onescreen.go)
		screen := m.oneDraw()
		if m.oneShowing() {
			m.agents.CursorShown() // the list and its cursor mark are on the screen now
		}
		return screen
	}
	return ""
}

// nodePromptMinHeight is the shortest terminal that gives a long question a
// second bottom row. Below it the question stays on one row (and is cut).
const nodePromptMinHeight = 8

// nodePrompt is the typed prompt or question that takes the bottom line over,
// and the rest of it when it is too wide for one row (which then goes on a
// second row, so its y/n is never cut off). Both are "" when nothing is asked.
func (m *Model) nodePrompt() (first, rest string) {
	prompt := m.statusPrompt()
	if p := m.agentsPromptView(); p != "" && !m.line.open() {
		prompt = p
	}
	if prompt != "" && m.notice != "" {
		// A refusal of the typed answer stays readable above the question.
		first, rest = m.notice, prompt
	} else {
		first, rest = ui.SplitPrompt(prompt, m.width)
	}
	if m.height < nodePromptMinHeight {
		first, rest = strings.TrimSpace(first+" "+rest), ""
	}
	return first, rest
}

// layout returns the inner width of the left and right panes and the inner
// height of both. Borders take 2 columns and 2 rows from each pane, and the
// status bar takes one row of the terminal.
func (m *Model) layout() (treeW, rightW, paneH int) {
	treeOuter := m.treeOuterWidth()
	rightOuter := m.width - treeOuter
	treeW = max(1, treeOuter-2)
	rightW = max(1, rightOuter-2)
	paneH = max(1, m.height-1-2)
	if _, rest := m.nodePrompt(); rest != "" {
		paneH = max(1, paneH-1) // a long question takes a second bottom row
	}
	return treeW, rightW, paneH
}

// treeOuterWidth is the left pane's width with its border: 30% of the screen.
func (m *Model) treeOuterWidth() int {
	return m.width * 30 / 100
}

// cursorRow is the row the highlight is on. Rows shift when nodes are added
// or folded, so we keep the node's ID and look the row up each time.
// ui.VisibleNodes leaves out the children of collapsed nodes, so a cursor on a
// hidden node is not found; the walk up to the parent then lands on the
// nearest ancestor that is listed, and row 0 if none is. (pointCursorAt
// unfolds ancestors, so normally the cursor is never on a hidden node.)
func (m *Model) cursorRow() int {
	visible := m.visibleNodes()
	for id := m.cursorID; id != ""; {
		for i, n := range visible {
			if n.ID == id {
				return i
			}
		}
		node := m.tree.Get(id)
		if node == nil {
			// A finished row with nothing left to hold: land on what held it.
			if parent, ok := tree.GroupParent(id); ok {
				id = parent
				continue
			}
			break
		}
		id = node.ParentID
	}
	return 0
}

// quit stops all work, saves the session and tells
// Bubbletea to exit.
func (m *Model) quit() (tea.Model, tea.Cmd) {
	m.agents.CheckSignInOffer(m.notice)
	release := m.closeQuit() // closes under way stop; their claims go back before the quit (close_quit.go)
	m.agentsQuit()           // end the polling loop; the Claude sessions keep running
	m.autopilotQuit()        // give back the autopilot's runner lock; the run stays on disk
	m.machinesQuit()
	m.reviewQuit()
	m.treeQuit()
	if release != nil {
		return m, tea.Sequence(release, tea.Quit)
	}
	return m, tea.Quit
}

// isInputMsg reports whether msg comes from the Bubbles text input or its
// cursor. Their blink and paste message types are unexported, so we match on
// the package they were defined in.
func isInputMsg(msg tea.Msg) bool {
	switch reflect.TypeOf(msg).PkgPath() {
	case "github.com/charmbracelet/bubbles/textinput", "github.com/charmbracelet/bubbles/cursor":
		return true
	}
	return false
}
