package agentsview

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the Agents view and the loop that keeps it current.
//
// The idea in plain words: Claude Code sessions live in another program, so
// Arbor asks that program "what sessions do you have?" every 3 seconds and
// draws the answer. Asking can be slow, so it never happens inside Update
// (which must return at once). It happens in a tea.Cmd: a function Bubbletea
// runs on its own goroutine. When the function finishes, its return value
// arrives back in Update as a message (claudePollMsg), and only then does
// Arbor touch its state. That is the whole Bubbletea loop in one example.
//
// The starting of sessions and the Claude nodes in the tree are in
// claude_nodes.go.

const (
	// PollInterval is how long Arbor waits between asking for the session list
	// when there is no "poll_seconds" setting (in tests).
	PollInterval = 3 * time.Second
	// callTimeout limits one claude call made for the view.
	callTimeout = 20 * time.Second
)

// ---- messages ----
//
// Each of these is a tea.Msg: a plain struct a tea.Cmd returns when its work
// is done. Update receives it and reads the fields.

// ClaudePollMsg is the answer to one "list the sessions" call.
type ClaudePollMsg struct {
	Sessions []claudecode.Session
	// ShellOnly are the unlisted start records the poll checked, and whether
	// each pane holds only its shell now (the agent quit inside a wrapper
	// shell): such a record shows no row but is kept (agents_desk.go).
	ShellOnly []startedPane
	// ShownGone is the pane this Arbor shows beside itself when tmux says it
	// is gone or no longer marked (another Arbor window stopped the agent):
	// this Arbor lets go of it (live.go letGoOfGone). "" when nothing is.
	ShownGone string
	Groups    map[string]SessionGroup
	Err       error
	At        time.Time // when the call began (see Model.sync for why)
	// Outside is the sessions Arbor did not start, by list id (agents_outside.go).
	Outside map[string]OutsideSession
	// Recognised are the ones of Outside whose start left Arbor's marks and
	// that pass every check: agents Arbor started (agents_outside.go).
	Recognised map[string]recognisedAgent
	// What a restore after a restart needs (agents_restore.go): Starts is each
	// listed terminal session's process start time from its card, by list id;
	// PIDStarts the start time of each recorded agent process that is still
	// running, out of the PIDsAsked; PIDsRead says ps answered cleanly (only
	// then is a pid missing from PIDStarts not running).
	Starts    map[string]string
	PIDStarts map[int]string
	// PaneStarts are the start times of the panes' first processes that are
	// not themselves the listed claude (a wrapper shell), for the tracking
	// facts (tracking.Sighting).
	PaneStarts map[int]string
	// Repairs is, for each stale record of the open project, the one live
	// process its agent provably runs as now; RepairTried the refused
	// candidates with when they were checked; RepairsRead says the poll's tmux
	// read worked, so they were judged at all (agents_repair.go).
	Repairs     map[string]repairFound
	RepairTried map[string]time.Time
	RepairsRead bool
	PIDsAsked   []int
	PIDsRead    bool

	// What the same poll learned about the desk (see agents_desk.go).
	Tmux          tmuxResult
	Codex         CodexResult                  // the Codex agents in tmux (agents_codex.go)
	Worktrees     map[string][]WorkerWorktree  // by project id; only set when worktreesRead
	WorktreesRead bool                         // worktrees are read every other poll
	Projects      map[string]workspace.Project // every project by id (nil when the list could not be read)
	Parents       map[string]string            // each project's parent project by id, from the folders (agents_groups.go)

	Tokens     map[string]tokens.Figure  // context figures by row key (agents_tokens.go)
	TokensRead bool                      // the figures were read (the Claude list worked)
	Last       map[string]string         // each agent's last message by row key (agents_slim.go)
	CatchUps   map[string]tokens.CatchUp // each Claude agent's recap and handoffs by row key (agents_catchup.go)

	Quiet QuietResult // the fingerprints of the working tmux agents, every other poll (agents_quiet.go)

	// What the same poll learned about the leads' workers (agents_crew.go).
	Crews        map[string]crew.Lead // by session id
	CrewsRead    bool                 // the crew files were read (not when there is no home folder)
	Version      string               // Claude Code's version, when it was asked for
	VersionAsked bool
}

// ClaudeTickMsg arrives when the pause between two polls is over.
type ClaudeTickMsg struct{}

// ---- state ----

// SessionGroup says which project a session belongs to.
type SessionGroup struct {
	ProjectID   string
	ProjectName string
	Path        string // the project's folder, for its worker worktrees
	Found       bool   // false means "Other"
}

// agentsState is everything the Agents view and the polling loop remember.
type agentsState struct {
	Ctx    context.Context    // cancelled on quit; every claude call uses it
	Cancel context.CancelFunc // cancels ctx

	PollEvery   time.Duration // if not zero, the pause between polls instead of the setting; tests shorten it
	Polling     bool          // a poll is in flight (never more than one)
	TickPending bool          // a tick is already waiting (never more than one)
	Stopped     bool          // Arbor is quitting: no new work
	Found       bool          // the claude program was found on PATH

	Sessions []claudecode.Session    // the last list that worked
	Groups   map[string]SessionGroup // project of each session, by id (the folders' answer with the m filings applied, see refile)
	Polled   bool                    // a poll has worked at least once
	PollErr  string                  // why the latest poll failed, "" when it worked

	CursorKey string // which row the cursor is on (see rowKey)
	NextUpKey string // the agent the next-up key last jumped to (agents_nextup.go)
	NextUpIdx int    // its place in the jump order
	// NextUpProject is the project the jump order puts first: the one the
	// cursor was in when the owner began pressing the key (nextUpProject).
	NextUpProject string
	Cursor        int // that row's index, used if the row disappears
	// cursorAgent is the agent the cursor's row stood for the last time it
	// was found (rowAgent), and cursorAgentKey that row's key: when a pause,
	// a restart or a :close gives the same agent a row under another key,
	// the cursor follows it there (CursorIndex).
	cursorAgent    cursorAgentID
	cursorAgentKey string

	Deleted map[string]time.Time // when d deleted each session, to ignore an older poll (agents_delete.go)

	EmptyPolls int // empty lists in a row after a non-empty one
	Polls      int // how many polls have worked

	Prompt Prompt

	// Test stand-ins for the git and tmux steps of a branch (agents_branch.go); nil in the real app.
	gitOps  gitOps
	diffOps diffOps // the diff pane's git (agents_diff.go); nil in the real app
	startFn starter
	// launchArgv reads a process's argument list; nil means the system's (tests stand in).
	launchArgv func(pid int) ([]string, error)

	// The desk: agents that live in tmux sessions (see agents_desk.go).
	TmuxNames     map[string]string           // Claude session id -> hosting tmux session
	TmuxPanes     map[string]string           // Claude session id -> the tmux pane it runs in, to read exactly that pane (agents_quiet.go)
	PanePIDs      map[string]int              // Claude session id -> its pane's first process (internal/tracking)
	PaneStarts    map[int]string              // those processes' start times, for the ones that are not the claude itself
	OwnSession    string                      // the tmux session Arbor runs in, "" outside tmux
	Started       map[string]StartedAgent     // tmux sessions Arbor started this run, by name
	Outside       map[string]OutsideSession   // sessions Arbor did not start, by list id (agents_outside.go)
	Recognised    map[string]recognisedAgent  // of those, the ones the marks of their start prove Arbor's own (agents_outside.go)
	restore       restoreState                // what the last poll read for restores, and the R line (agents_restore.go)
	outside       outsideOps                  // where cards are read and how a process is checked; zero in the real app
	Worktrees     map[string][]WorkerWorktree // worker worktrees by project id
	PollCount     int                         // polls started, to read worktrees every other one
	StartingAgent bool                        // an agent start is in flight
	// picks are the starts this window's user made with c, by the name asked
	// for, with where the cursor was and the input count then (pointAtStarted).
	picks map[string]startPick
	// inputs counts the user's keys and clicks (NoteUserInput).
	inputs int
	// startKey is the row the cursor started on before the user moved,
	// kept once a poll has worked (CursorIndex).
	startKey string
	// pendingNodes are worktree starts for a project that could not be locked
	// when they ended; the next polls record them (recordWorktreeStart).
	pendingNodes []AgentStartedMsg
	NewAgent     *newAgent     // the identity "New identity..." is making (agents_newagent.go)
	PickerSkip   *bool         // the picker's Permissions line for this run of Arbor; nil follows the default_permissions setting (agents_picker.go)
	Picker       *agentPicker  // non-nil while the c picker is open
	Preview      ScreenPreview // the selected tmux agent's screen, in memory only (agents_preview.go)
	Diff         diffState     // the right pane's diff mode (agents_diff.go), in memory only
	Answer       answerState   // the reply box and the answer in flight (answer.go)
	CodexPanes   []CodexPane   // Codex agents found in tmux, with their state (agents_codex.go)
	Flip         FlipState     // the two agents shown beside Arbor last, for the flip key (agents_flip.go)

	// Filing an agent under another project (m, agents_filing.go).
	Filings    map[string]workspace.AgentFiling // the saved choices by tmux session, as of the last poll
	FilePicker *filingPicker                    // non-nil while the m list is open
	autoGroups map[string]SessionGroup          // the poll's grouping by folder, before any filing
	autoCodex  []CodexPane                      // the poll's Codex panes, before any filing

	// Projects as the unit (agents_projects.go). All three are memory only.
	Folded     map[string]bool              // project headings folded this run, by project id (Other has its own flag, below)
	OtherOpen  bool                         // the user opened "Other"; it starts folded to a count
	Projects   map[string]workspace.Project // every project by id, from the poll
	Parents    map[string]string            // each project's parent project by id, from the poll (agents_groups.go)
	FoldPrefix bool                         // z was pressed (vim mode off): the next o, c or a folds

	// The Quiet check (agents_quiet.go). Fingerprints are kept in memory only.
	// The token figures (agents_tokens.go): the last read, and the cache the poll reads through.
	Tokens     map[string]tokens.Figure // by row key
	TokenCache *tokens.Cache
	Last       map[string]string // each agent's last message by row key, read from its conversation file (agents_slim.go)
	// The catch-up lines (agents_catchup.go): each Claude agent's recap and
	// handoffs by row key, the handoffs already logged, and when Arbor first looked.
	CatchUps    map[string]tokens.CatchUp
	catchLogged map[string]bool
	catchSince  time.Time
	Since       map[string]stateStamp  // when each row entered its state, by row key
	Quiet       map[string]*quietTrack // by tmux session: what its screen looked like and for how long
	QuietAfter  time.Duration          // if not zero, the threshold instead of the setting; tests shorten it
	Now         func() time.Time       // the clock of the quiet check; nil means time.Now, tests move it

	// Leads and their workers (agents_crew.go). All memory only: nothing
	// from a transcript is written to disk.
	Crews        map[string]crew.Lead    // each session's workers by session id, from the last poll
	CrewVersion  string                  // Claude Code's version, shown with the "can't read" note ("" when unknown)
	VersionTried bool                    // the version was asked for (once per run)
	CrewOpen     map[string]bool         // the user's fold choice per lead row key (true is open)
	FinishedOpen map[string]bool         // per lead row key: its "N finished" row is open
	CrewReports  map[string]*reportTrack // what is known about each BLOCKED report
	CrewBaseline bool                    // a poll has read the crews: blocked reports found before it make no noise

	// :worktrees (agents_worktrees.go): the leftover worker folders are only
	// listed while ShowWorktrees is on.
	ShowWorktrees bool
	wtReader      worktreeStatter

	// openAll lays every project and every lead's workers out open while the
	// Tree looks up a row (see treeRows). It is set only for that call.
	openAll bool
}

// EnableClaude turns on Claude Code support with this client. Without it
// (in tests) nothing talks to claude and the view says so.
func (m *State) EnableClaude(c *claudecode.Client) {
	ctx, cancel := context.WithCancel(context.Background())
	m.claude = c
	m.agents = agentsState{
		Ctx: ctx, Cancel: cancel,
		Found:   c.Available(),
		Started: map[string]StartedAgent{},
	}
}

// StopClaude ends the polling loop and cancels any claude call in flight.
// The sessions themselves keep running: they belong to Claude Code, not Arbor.
// It is safe to call more than once.
func (m *State) StopClaude() {
	m.agents.Stopped = true
	if m.agents.Cancel != nil {
		m.agents.Cancel()
	}
}

// claudeEnabled reports whether this run has a claude client at all.
func (m *State) claudeEnabled() bool { return m.claude != nil && m.agents.Ctx != nil }

// ---- the polling loop ----

// StartClaude is what Init runs: ask for the sessions once now, and make sure
// the loop keeps going even when claude is missing (it may be installed later).
func (m *State) StartClaude() tea.Cmd {
	if !m.claudeEnabled() {
		return nil
	}
	if cmd := m.pollNow(); cmd != nil {
		return cmd
	}
	return m.scheduleTick()
}

// pollNow returns a command that lists the sessions, or nil when it should not
// (claude is missing, Arbor is quitting, or a poll is already in flight).
// The nil for "already in flight" is what keeps it to one poll at a time.
func (m *State) pollNow() tea.Cmd {
	a := &m.agents
	if !m.claudeEnabled() || a.Stopped || a.Polling {
		return nil
	}
	a.Found = m.claude.Available()
	if !a.Found {
		return nil
	}
	a.Polling = true
	// Copy what the goroutine needs now. The function below runs later on
	// another goroutine and must not read the model.
	client, ctx, ws, desk := m.claude, a.Ctx, m.host.Workspace(), m.desk
	knownOwn, started := a.OwnSession, a.startedNames()
	ownPane := m.ownPane() // the pane Arbor runs in: the quiet check never reads it
	startedNow := maps.Clone(a.Started)
	shellCands := a.shellCandidates() // agents_desk.go: start records whose pane may hold only a shell now
	cardsDir, psStart := m.cardOps()
	a.PollCount++
	readWorktreesNow := a.PollCount%2 == 1 // every other poll, starting with the first
	openProject := m.host.Project()
	runQuiet := m.runQuietCheck()
	if a.TokenCache == nil {
		a.TokenCache = &tokens.Cache{}
	}
	tokenCache, userHome := a.TokenCache, m.host.UserHome()
	reader, askVersion := m.crewReaderNow(), !a.VersionTried // agents_crew.go
	knownNames := maps.Clone(a.TmuxNames)                    // which sessions host a Claude agent, for the quiet check if the Claude list fails
	shown := m.liveOrigins()                                 // the pane shown beside Arbor and its own session (live.go)
	ownShown := shown                                        // what this Arbor itself shows, to see whether it is still there
	readMarks := m.readOnly && desk != nil                   // arbor report: no sidebar, so the marks on the panes say it (tmuxdesk MarkedOrigins)
	recorded := m.recordedPIDs()                             // the agent processes the tree recorded (agents_restore.go)
	recog := m.recogniseSetup()                              // what the marks of an agent Arbor started are checked with (agents_outside.go)
	repair := m.repairSetup()                                // the stale records to look for, and what was refused before (agents_repair.go)
	began := time.Now()
	return func() tea.Msg {
		callCtx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		sessions, err := client.List(callCtx, claudecode.ListOptions{All: true})
		msg := ClaudePollMsg{Sessions: sessions, Err: err, At: began}
		if readMarks {
			// An agent another Arbor here shows beside itself keeps its own
			// name, not that Arbor's session (the laptop's list showed
			// "arbor" for it).
			shown = desk.MarkedOrigins(callCtx)
		}
		if !readMarks && desk != nil {
			for pane := range ownShown {
				if !desk.StillShown(callCtx, pane) {
					msg.ShownGone = pane // another window stopped it (live.go)
				}
			}
		}
		msg.Codex = AskCodex(callCtx, desk, ws) // independent of the Claude list
		applyShown(&msg, shown)
		if err != nil {
			msg.Quiet = AskQuiet(callCtx, desk, runQuiet, QuietTargets(nil, knownNames, nil, ownPane, knownOwn, msg.Codex.Panes))
			return msg
		}
		allCards := liveCardsAll(cardsDir, psStart) // every card whose process is really alive (agents_outside.go)
		cards := interactiveCards(allCards)         // the cards of the terminal sessions
		applyCards(msg.Sessions, cards)
		GiveIDs(msg.Sessions, startedPIDs(startedNow))
		msg.Starts = cardStarts(msg.Sessions, cards)
		var asked map[int]bool
		msg.PIDStarts, asked = readStarts(psStart, recorded)
		msg.PIDsRead, msg.PIDsAsked = asked != nil, answeredPIDs(recorded, asked) // agents_restore.go
		msg.Groups = groupSessions(ws, msg.Sessions)
		msg.Projects = projectsByID(ws)
		msg.Parents = projectParents(msg.Projects) // which project sits inside which (agents_groups.go)
		msg.Tmux = askTmux(callCtx, desk, msg.Sessions, knownOwn, started)
		msg.ShellOnly = onlyShells(callCtx, desk, msg.Tmux, shellCands)
		msg.PaneStarts = paneStarts(psStart, msg.Sessions, msg.Tmux.PanePIDs)
		if !readMarks && msg.Tmux.Marked {
			// An agent another Arbor window shows beside itself keeps its own
			// name too (window B listed it under window A's session, and
			// :close went wrong). Read only when such a pane is there.
			shown = withShownElsewhere(shown, desk.ShownOrigins(callCtx))
		}
		// The pane shown beside Arbor is put back under its own session before
		// anything reads the answer (live.go): the outside check below, the
		// project marks and the restart rows' "in Arbor's own session" all
		// read these names.
		applyShown(&msg, shown)
		shownMarks(callCtx, desk, &msg.Tmux, shown)
		msg.Sessions = withoutOwnChildren(msg.Sessions, msg.Tmux.Throwaway)
		msg.Outside = outsideSessions(msg.Sessions, cards, msg.Tmux)
		msg.Recognised = recogniseOwn(recog, msg.Outside, allCards, msg.Tmux, msg.Projects)
		if msg.Tmux.Ok { // a failed tmux read keeps the last mapping, which may name a dead process's pane
			msg.Repairs, msg.RepairTried = findRestarted(repair, allCards, msg.Sessions, msg.Tmux, msg.PIDStarts, asked, time.Now())
			msg.RepairsRead = true
		}
		msg.Quiet = AskQuiet(callCtx, desk, runQuiet, QuietTargets(msg.Sessions, msg.Tmux.Names, msg.Tmux.Panes, ownPane, msg.Tmux.Own, msg.Codex.Panes))
		if readWorktreesNow {
			msg.Worktrees = readWorktrees(callCtx, worktreeProjects(openProject, msg.Groups))
			msg.WorktreesRead = true
		}
		msg.Tokens, msg.Last = readFiles(tokenCache, tokenTargets(userHome, codexHome(userHome), msg.Sessions, msg.Tmux.Names, msg.Codex.Panes))
		msg.CatchUps = readCatchUps(tokenCache, tokenTargets(userHome, codexHome(userHome), msg.Sessions, msg.Tmux.Names, msg.Codex.Panes))
		msg.TokensRead = true
		readCrews(callCtx, &msg, reader, client, askVersion)
		return msg
	}
}

// scheduleTick waits one poll interval and then sends a claudeTickMsg.
// tea.Tick is Bubbletea's timer: it returns a command that sleeps and then
// produces a message. At most one tick is waiting at a time, so the loop
// can never fork into two.
func (m *State) scheduleTick() tea.Cmd {
	a := &m.agents
	if !m.claudeEnabled() || a.Stopped || a.TickPending {
		return nil
	}
	a.TickPending = true
	return tea.Tick(m.PollDelay(), func(time.Time) tea.Msg { return ClaudeTickMsg{} })
}

// PollDelay is the pause before the next poll: the "Agents poll" setting from
// the Settings page, read each time so a change applies from the next poll on.
// The pollEvery field wins when set (tests use it), and without settings
// the built-in default is used.
func (m *State) PollDelay() time.Duration {
	if m.agents.PollEvery > 0 {
		return m.agents.PollEvery
	}
	if every, ok := m.host.PollSetting(); ok {
		return every
	}
	return PollInterval
}

// handleClaudeMsg is where the results of every claude command arrive.
func (m *State) handleClaudeMsg(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case ClaudeTickMsg:
		return m.handleTick()
	case ClaudePollMsg:
		return m.handlePoll(msg)
	case AgentStartedMsg:
		return m.HandleAgentStarted(msg)
	case PromptSentMsg:
		return m.HandlePromptSent(msg)
	case PreviewMsg:
		return m.handlePreview(msg)
	case TrustProbeMsg:
		return m.handleTrustProbe(msg)
	}
	return nil
}

// handleTick starts the next poll. If none can start (claude is missing) it
// ticks again so the loop survives; if one is in flight, that poll will
// schedule the next tick itself.
func (m *State) handleTick() tea.Cmd {
	a := &m.agents
	a.TickPending = false
	if a.Stopped {
		return nil
	}
	if cmd := m.pollNow(); cmd != nil {
		return cmd
	}
	if !a.Polling {
		return m.scheduleTick()
	}
	return nil
}

// handlePoll takes in one poll result. A failed poll keeps the last good list
// and only leaves a quiet note.
func (m *State) handlePoll(msg ClaudePollMsg) tea.Cmd {
	a := &m.agents
	a.Polling = false
	if a.Stopped {
		return nil
	}
	for _, line := range m.notes.take() { // a start's note (agents_startnotes.go)
		m.host.LogEvent(line)
	}
	m.letGoOfGone(msg.ShownGone) // live.go
	for _, name := range m.notes.takeLeft() {
		// The agent that had this session runs under another name now, and
		// the session holds a shell (tmuxdesk RestoreRecorded): its start
		// record would show as an agent still starting.
		delete(m.agents.Started, name)
	}
	msg.Sessions = m.withoutDeleted(msg.Sessions, msg.At) // agents_delete.go
	m.rememberHistory()                                   // the facts about the agents before this poll replaces them (agents_history.go)
	if msg.Codex.Ok {                                     // a failed tmux call keeps the last answer
		a.autoCodex = msg.Codex.Panes
		a.CodexPanes = m.filedCodex(msg.Codex.Panes) // agents_filing.go
	}
	var events []common.AgentEvent // what happened this poll, given to the listeners at the end
	var team tea.Cmd               // the team files' model questions (agents_team.go)
	switch {
	case msg.Err != nil:
		a.PollErr = common.ClaudeErrorText(msg.Err)
	case len(msg.Sessions) == 0 && len(a.Sessions) > 0 && a.EmptyPolls+1 < MissesToRemove:
		// Every session vanishing at once is more likely a hiccup in claude
		// than the truth, so treat it like a failed poll and judge nothing.
		// Only a streak of empty lists is believed.
		a.EmptyPolls++
		a.PollErr = "claude listed no sessions at all"
	default:
		prev, hadPolled := m.agentsSeen() // for the notifications (notify.go)
		a.EmptyPolls = 0
		a.PollErr = ""
		a.Sessions, a.autoGroups, a.Polled = msg.Sessions, msg.Groups, true
		a.restore.take(msg)      // agents_restore.go
		if msg.Projects != nil { // a list that could not be read keeps the old one
			a.Projects, a.Parents = msg.Projects, msg.Parents
		}
		if msg.Tmux.Ok { // a failed tmux call keeps the last mapping
			a.TmuxNames, a.TmuxPanes, a.OwnSession = msg.Tmux.Names, msg.Tmux.Panes, msg.Tmux.Own
			a.PanePIDs, a.PaneStarts = msg.Tmux.PanePIDs, msg.PaneStarts
			a.Outside, a.Recognised = msg.Outside, msg.Recognised
			a.forgetGoneAgents(msg.Tmux.Live, msg.At)
			a.markShellOnly(msg.ShellOnly)
		}
		m.loadFilings(msg) // the m choices: drop those of gone agents, then read (agents_filing.go)
		m.refile()         // the groups by folder with the choices on top
		if msg.TokensRead {
			a.Tokens, a.Last = msg.Tokens, msg.Last
			m.takeCatchUps(msg.CatchUps) // agents_catchup.go
		}
		if msg.WorktreesRead {
			a.Worktrees = msg.Worktrees
		}
		a.Polls++
		m.takeInCrews(msg) // agents_crew.go
		events = m.queueAgentEvents(prev, hadPolled)
		events = append(events, m.crewEvents()...) // a worker newly blocked
		m.recordPendingWorktrees()                 // a start whose project was held elsewhere, before its project's sync
		m.host.SyncNodes(msg.At)
		team = m.syncTeam(msg)
	}
	events = append(events, m.ApplyQuiet(msg.Quiet, msg.At)...)
	m.trackStates()
	m.EmitAgentEvents(events) // every listener hears all of this poll's events, once
	return tea.Batch(m.scheduleTick(), m.fetchPreview(), m.probeTrust(), team)
}

// groupSessions works out each session's project from the folder it runs in.
// A worktree folder lies inside its repository, so it maps to the repository's
// project. It runs inside the poll command, not in Update, because it reads
// the project list from disk.
func groupSessions(ws *workspace.Workspace, sessions []claudecode.Session) map[string]SessionGroup {
	groups := map[string]SessionGroup{}
	for _, s := range sessions {
		p, ok, err := projectForDir(ws, s.Cwd)
		if err == nil && !ok {
			// A linked worktree of a project's repo that lies elsewhere:
			// the session belongs to the repo's project.
			if repo := linkedWorktreeRepo(s.Cwd); repo != "" {
				p, ok, err = projectForDir(ws, repo)
			}
		}
		if err == nil && ok {
			groups[s.ID] = SessionGroup{ProjectID: p.ID, ProjectName: p.Name, Path: p.Path, Found: true}
		}
	}
	return groups
}

// ---- rows ----

// Row is one selectable or heading row of the Agents list.
type Row struct {
	ui.AgentRow
	Key      string              // identifies the row across refreshes; "" for a heading
	NodeID   string              // set on an Arbor row
	Session  *claudecode.Session // set on a Claude Code session row
	TmuxName string              // set on an agent that lives in a tmux session
	Worktree string              // set on a worker worktree row: the folder R reviews
	PaneDir  string              // set on a Codex agent: the folder its tmux pane is in
	Rank     agentRank           // sort position of the state (see stateRank)
	Outside  *OutsideSession     // set on a session Arbor did not start (agents_outside.go)

	// A worker of a lead (agents_crew.go): it is drawn under its lead's row.
	// Worktree is also set when Arbor already listed the worker's folder.
	Worker   bool
	LeadKey  string // the lead's row key
	LeadID   string // the lead's session id
	WorkerID string // the agent id
	// FinishedGroup marks the "N finished" row that stands for a lead's
	// finished workers (agents_crew.go). Its LeadKey names the lead.
	FinishedGroup bool
	// WorkersGroup marks the "3 workers · 1 needs you" line that stands for a
	// lead's live workers (agents_crew.go). Enter opens and closes it.
	WorkersGroup bool

	// Head is true on a project's heading, which the cursor can rest on (to
	// fold it, start an agent into it, or jump to the agent that needs you).
	// projectID says which project's block a row is in, "" for Other (see
	// agents_projects.go). The note under an empty heading is a Header row
	// that is not a Head: the cursor skips it.
	Head      bool
	ProjectID string
	// Level is how deep the row's project sits inside other projects (0 for
	// a top-most one): a child project's heading and rows are drawn one step
	// in per level (agents_groups.go).
	Level int

	// Remote is set on a row of another machine (agents_machines.go) and on a
	// machine's heading. Such a row has none of the local fields above
	// (Session, TmuxName, NodeID, Worktree, PaneDir, LeadKey, LeadID,
	// WorkerID): nothing local may act for it.
	Remote *RemoteRef
}

// Selectable reports whether the cursor may rest on the row: everything but
// the faint note under an empty heading.
func (r Row) Selectable() bool { return !r.Header || r.Head }

// AgentRows builds the list: every listed project by name (Arbor's paused and
// stopped agents, then its Claude sessions), then "Other".
// Inside a project the project's lead (set with :lead) comes first, then any
// other agent that has workers of its own, then the rest in desk order: who
// needs you, who is working, who is idle, then the finished ones; by name
// within a state (and the same order inside the first two groups). A
// project the user folded (za) shows only its heading (projectBlock).
func (m *State) AgentRows() []Row { return m.agentRowsWith(true) }

// agentRowsWith is agentRows; honorFolds false lists every project open, which
// enter on a heading uses to find the agent inside a folded one.
func (m *State) agentRowsWith(honorFolds bool) []Row {
	byGroup := map[string][]Row{} // sessions by project id, "" for Other
	names := map[string]string{}
	f := m.readWhoFacts()
	for _, s := range m.agents.Sessions {
		if f.ix.Stopped(s.ID) {
			continue // the process w or p just stopped, until the next poll drops it: its paused row stands for it (tracking rule row 2)
		}
		g := m.agents.Groups[s.ID]
		id := ""
		if g.Found {
			id = g.ProjectID
			names[id] = g.ProjectName
		}
		byGroup[id] = append(byGroup[id], m.sessionRow(f, s))
	}
	m.addCodexRows(byGroup, names)
	for id, unlisted := range m.unlistedRows() {
		byGroup[id] = append(byGroup[id], unlisted...)
		if _, ok := names[id]; !ok && id != "" {
			names[id] = m.projectNameOf(id)
		}
	}
	for id, rows := range byGroup {
		for i := range rows {
			rows[i].ProjectID = id // the sort asks whose lead a row is, which needs its project (projectBlock sets it again for the whole block)
		}
		m.sortDesk(rows)
		byGroup[id] = m.indentSpecialists(m.nestCrews(rows)) // each lead's workers go right under it (agents_crew.go); the specialists sit one step in under the project's lead
	}
	for _, p := range m.host.ProjectTrees() { // every project's paused and stopped agents, under that project
		if rows := arborRows(p); len(rows) > 0 {
			byGroup[p.ID] = append(rows, byGroup[p.ID]...)
		}
	}
	// Every listed project shows, with agents or without (the owner starts
	// agents somewhere new from here), plus any project that still has rows.
	// No project is special: none is "open", none comes first. Personal has
	// no folder, so nothing can start in it: it shows only with agents.
	listed := m.listedProjectIDs()
	var ids []string
	for _, id := range listed {
		if id != workspace.PersonalID {
			ids = append(ids, id)
		}
	}
	for id := range byGroup {
		if id != "" && len(byGroup[id]) > 0 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	name := func(id string) string {
		if n, ok := names[id]; ok {
			return n
		}
		return m.projectNameOf(id)
	}
	// The projects as groups (agents_groups.go): by name, a child under its
	// parent.
	tree := m.projectTree(ids, name)
	inside := map[string][]Row{} // each project's agents plus everything in the projects inside it
	shown := map[string]bool{}
	for _, p := range tree {
		shown[p.id] = true
	}
	for _, p := range tree {
		for _, id := range append([]string{p.id}, m.ancestorsOf(p.id)...) {
			if shown[id] {
				inside[id] = append(inside[id], byGroup[p.id]...)
			}
		}
	}
	var rows []Row
	hiddenUnder := -1 // while a folded project's group is skipped: its level
	for i, p := range tree {
		if hiddenUnder >= 0 && p.level > hiddenUnder {
			continue
		}
		hiddenUnder = -1
		hasChildren := i+1 < len(tree) && tree[i+1].level > p.level
		block := m.projectBlock(p.id, name(p.id), byGroup[p.id], inside[p.id], hasChildren, true, honorFolds)
		for j := range block {
			block[j].Level = p.level
		}
		rows = append(rows, block...)
		if honorFolds && m.isFolded(p.id) {
			hiddenUnder = p.level
		}
	}
	rows = append(rows, m.projectBlock("", "Other", byGroup[""], byGroup[""], false, false, honorFolds)...)
	rows = append(rows, m.recentBlock(honorFolds)...) // agents_history.go
	if !m.agents.openAll {
		// The other machines' rows come last (agents_machines.go). The Tree's
		// lookups (treeRows) never see them: they are not this computer's.
		rows = append(rows, m.machineBlocks(honorFolds)...)
	}
	return rows
}

// arborRows lists one project's paused agents and agents stopped by a
// restart: their sessions are gone, so these rows stand in for them. Claude
// nodes that run are listed through their sessions.
func arborRows(p ProjectTree) []Row {
	var rows []Row
	for _, n := range ui.AllNodes(p.Tree) {
		if n.Type.IsAgent() && n.Paused {
			// A paused agent is stopped on purpose, so Claude no longer lists it;
			// its row stays here (dim) so w resumes it and P ships it.
			rows = append(rows, Row{
				AgentRow:  ui.AgentRow{Name: arborRowName(n), State: "paused", Dim: true},
				Key:       NodeRowKey(p.ID, n.ID),
				NodeID:    n.ID,
				ProjectID: p.ID,
			})
			continue
		}
		if n.Type == tree.NodeAgent && n.StoppedByRestart {
			// Its process ended with a restart, so Claude no longer lists it; its
			// row stays (dim) so R or w restores it (agents_restore.go).
			rows = append(rows, Row{
				AgentRow:  ui.AgentRow{Name: arborRowName(n), State: StoppedByRestartWords, Dim: true},
				Key:       NodeRowKey(p.ID, n.ID),
				NodeID:    n.ID,
				ProjectID: p.ID,
			})
			continue
		}
	}
	return rows
}

// arborRowName is the name a paused or stopped agent's row shows: its
// record's title, except for a branch, whose title is "branch: " and its
// task: it shows the tmux name it ran under, the name its row had while it
// ran.
func arborRowName(n *tree.Node) string {
	if n.BranchKind == tree.BranchAgent && n.Process.TmuxSession != "" {
		return n.Process.TmuxSession
	}
	return n.Title
}

// NodeRowKey is the row key of a node row (arborRows): node ids repeat across
// projects, so the key names the project too.
func NodeRowKey(projectID, nodeID string) string { return "node:" + projectID + ":" + nodeID }

// NodeRowOf is the project and node a node row's key names; ok is false for
// any other key.
func NodeRowOf(key string) (projectID, nodeID string, ok bool) {
	rest, ok := strings.CutPrefix(key, "node:")
	if !ok {
		return "", "", false
	}
	projectID, nodeID, ok = strings.Cut(rest, ":")
	return projectID, nodeID, ok && projectID != "" && nodeID != ""
}

// sessionRow is the row of one Claude Code session: its name (the tmux session
// name when it lives in tmux), state in words and age. A session in one of the
// user's own terminals that Arbor can't map to a tmux session is marked
// "terminal" and drawn faint: Arbor offers no actions on it. An agent that
// Arbor started with permission prompts skipped carries a red "skip" tag.
func (m *State) sessionRow(f whoFacts, s claudecode.Session) Row {
	tmux := m.tmuxNameOf(s.ID)
	// s is this function's own copy of the session, so &s points at a copy
	// that nothing else changes. That is safe, and each row gets its own.
	row := Row{Key: "claude:" + s.ID, Session: &s, TmuxName: tmux, Rank: stateRank(s.State)}
	whom := m.whoOf(f, s) // who started it, by the tracking tables (origin.go)
	row.AgentRow = ui.AgentRow{Name: m.nameOf(whom, s), Age: common.ShortAge(s.Started), Runtime: runtimeClaude}
	if o, ok := m.agents.Outside[s.ID]; ok && tmux != "" && whom.outside() {
		row.Outside, row.Mark = &o, outsideMark(o) // found running in tmux, not started by Arbor (agents_outside.go)
	}
	if tmux == "" {
		row.State, row.Dim = "terminal", true
		return row
	}
	row.State = common.ClaudeStateWords(string(s.State))
	row.Warn = s.State == claudecode.StateNeedsYou
	w, blocked := m.openBlocked(s.ID)
	blocked = blocked && s.State != claudecode.StateNeedsYou
	if blocked {
		row.State, row.Warn, row.Rank = blockedWords(w), true, RankNeedsYou // agents_crew.go
	}
	if tmux != "" && s.State == claudecode.StateWorking && !blocked { // "quiet" must not overwrite "needs you (X blocked)"
		m.markQuiet(&row, tmux) // agents_quiet.go
	}
	if tmux != "" && m.StartedWithSkip(tmux) {
		row.Tag = "skip"
	}
	m.decorateRow(&row) // the session title (agents_title.go)
	m.markTokens(&row)  // context size and cold mark (agents_tokens.go)
	return row
}

// CursorIndex finds the cursor's row. Before the user has moved at all it is
// the first agent that needs you, else the first agent (see startRow). If the row the cursor was on has gone, it returns
// -1: nothing is selected until the user moves, so a key can never land on a
// different session that slid into the old place.
//
// One exception: the same agent under another key. Pausing an agent (w),
// :restart and :close stop its session, so its row comes back as a paused
// row, then as a starting one, then as its new session. The cursor follows
// that agent, and only it (followAgent).
//
// CursorIndex is deliberately not read-only, although views call it while
// drawing: each call remembers which agent the cursor's row stands for, and
// a follow moves Cursor and CursorKey to that agent's new row. Both happen on
// the screen thread (Update and View), never in a command.
func (m *State) CursorIndex(rows []Row) int {
	a := &m.agents
	for i, r := range rows {
		if r.Selectable() && r.Key == a.CursorKey {
			id := m.rowAgent(r)
			// A row keeps the record it was found with: a :close moves the
			// record on to the new process while the old session's row is
			// still listed, and without it two rows of the same name (an old
			// stopped record's among them) would leave the cursor nowhere.
			if prev := a.cursorAgent; id.node == "" && a.cursorAgentKey == r.Key && prev.project == id.project && prev.name == id.name {
				id.node = prev.node
			}
			a.cursorAgent, a.cursorAgentKey = id, r.Key
			return i
		}
	}
	if a.CursorKey != "" {
		if a.cursorAgentKey == a.CursorKey {
			i := m.followAgent(rows, a.cursorAgent)
			if i < 0 {
				// A folded agent has no row of its own any more: the
				// cursor goes on to the parent it was folded into.
				if parent, ok := m.foldedInto(a.cursorAgent); ok {
					i = m.followAgent(rows, parent)
				}
			}
			if i >= 0 {
				a.Cursor, a.CursorKey, a.cursorAgentKey = i, rows[i].Key, rows[i].Key
				return i
			}
		}
		return -1
	}
	// Once a poll has worked the start row is kept: until the user moves, the
	// cursor stays on it instead of hopping between projects as agents change
	// state (it is still "not moved": CursorKey stays empty).
	if a.startKey != "" {
		for i, r := range rows {
			if r.Selectable() && r.Key == a.startKey {
				return i
			}
		}
	}
	i := m.startRow(rows)
	if i >= 0 && a.Polled {
		a.startKey = rows[i].Key
	}
	return i
}

// cursorAgentID is the agent a row stands for across the keys its rows take:
// its project, its record (node) when Arbor has one, and its tmux session
// name. A paused or stopped agent's row has no tmux name of its own; its
// record keeps the one it ran under.
type cursorAgentID struct{ project, node, name string }

// followAgent is the row of the agent the cursor was on, -1 when there is no
// sure one. The agent's own record wins; without one, a row with the same
// name in the same project is taken only when it is the only such row and
// stands for no other record (names repeat: an old stopped record keeps the
// name it ran under).
func (m *State) followAgent(rows []Row, want cursorAgentID) int {
	if want.name == "" && want.node == "" {
		return -1
	}
	if want.node != "" {
		for i, r := range rows {
			if got := m.rowAgent(r); r.Selectable() && got.project == want.project && got.node == want.node {
				return i
			}
		}
	}
	if want.name == "" {
		return -1
	}
	found := -1
	for i, r := range rows {
		got := m.rowAgent(r)
		if !r.Selectable() || got.project != want.project || got.name != want.name {
			continue
		}
		if got.node != "" && want.node != "" && got.node != want.node {
			continue // another record's row under the same name
		}
		if found >= 0 {
			return -1 // two candidates: no guess
		}
		found = i
	}
	if found < 0 && want.node == "" {
		found = followByTmuxName(rows, want.name)
	}
	return found
}

// followByTmuxName is the one local row running under a tmux session name, in
// whatever project it is filed: a started agent's "starting" row is filed
// under the project it was started for, and the poll that lists it may file
// it by its folder. tmux names are unique on this computer; two rows of one
// name (an old stopped record's among them) are no sure answer: -1.
func followByTmuxName(rows []Row, name string) int {
	found := -1
	for i, r := range rows {
		if !r.Selectable() || r.Head || r.Remote != nil || r.Worker || r.TmuxName != name {
			continue
		}
		if found >= 0 {
			return -1
		}
		found = i
	}
	return found
}

// foldedInto is the parent agent a folded agent was merged into, by its
// record; ok is false for an agent that is not folded or has no parent agent
// on record.
func (m *State) foldedInto(id cursorAgentID) (cursorAgentID, bool) {
	if id.node == "" {
		return cursorAgentID{}, false
	}
	t := m.treeOf(id.project)
	if t == nil {
		return cursorAgentID{}, false
	}
	n := t.Get(id.node)
	if n == nil || n.Status != tree.StatusFolded || n.ParentAgentID == "" {
		return cursorAgentID{}, false
	}
	p := t.Get(n.ParentAgentID)
	if p == nil {
		return cursorAgentID{}, false
	}
	return cursorAgentID{project: id.project, node: p.ID, name: p.Process.TmuxSession}, true
}

// rowAgent is the agent a row stands for; the zero value for any row that is
// not one agent of this computer (a heading, a worker, another machine's
// row, a terminal session).
func (m *State) rowAgent(r Row) cursorAgentID {
	if r.Head || r.Header || r.Remote != nil || r.Worker || r.WorkersGroup || r.FinishedGroup {
		return cursorAgentID{}
	}
	id := cursorAgentID{project: r.ProjectID, name: r.TmuxName}
	t := m.treeOf(r.ProjectID)
	if t == nil {
		return id
	}
	if r.NodeID != "" {
		id.node = r.NodeID
		if n := t.Get(r.NodeID); n != nil && id.name == "" {
			id.name = n.Process.TmuxSession
		}
		return id
	}
	// A listed session's record carries its id; a starting row's record
	// carries "tmux:<name>" until the session is listed.
	for _, n := range ui.AllNodes(t) {
		if !n.Type.IsAgent() || n.Status == tree.StatusKilled {
			continue
		}
		if (r.Session != nil && n.ClaudeID == r.Session.ID) || (n.LiveKey != "" && n.LiveKey == r.Key) {
			id.node = n.ID
			break
		}
	}
	return id
}

// startRow is where the cursor starts before the user has moved: on the
// first agent that needs you, else on the first agent, else on the first
// project's heading. No project is preferred: every project's keys act in
// that project.
func (m *State) startRow(rows []Row) int {
	agent, head := -1, -1
	for i, r := range rows {
		switch {
		case !r.Selectable() || r.ProjectID == RecentKey:
			continue
		case r.Head:
			if head < 0 {
				head = i
			}
		case r.Worker || r.WorkersGroup || r.FinishedGroup || r.Worktree != "":
			continue // a lead's workers and leftover worktrees are not agents of their own here
		case effectiveRank(r) == RankNeedsYou:
			return i
		case agent < 0:
			agent = i
		}
	}
	if agent >= 0 {
		return agent
	}
	return head
}

// NearestSelectable is the index of the selectable row closest to position
// from, or -1 when no row can be selected.
func NearestSelectable(rows []Row, from int) int {
	best, bestDist := -1, 1<<30
	for i, r := range rows {
		if !r.Selectable() {
			continue
		}
		if d := abs(i - from); d < bestDist {
			best, bestDist = i, d
		}
	}
	return best
}

// abs is the absolute value of an int.
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// CursorRow returns the row under the Agents cursor.
func (m *State) CursorRow() (Row, bool) {
	rows := m.AgentRows()
	i := m.CursorIndex(rows)
	if i < 0 {
		return Row{}, false
	}
	return rows[i], true
}

// moveAgentCursor moves to the next selectable row in a direction (+1 or -1),
// skipping headings.
func (m *State) moveAgentCursor(delta int) {
	rows := m.AgentRows()
	i := m.CursorIndex(rows)
	if i < 0 {
		// The old row is gone: the first move picks the nearest row.
		if i = NearestSelectable(rows, m.agents.Cursor); i < 0 {
			return
		}
		m.agents.Cursor, m.agents.CursorKey = i, rows[i].Key
		return
	}
	for j := i + delta; j >= 0 && j < len(rows); j += delta {
		if rows[j].Selectable() {
			i = j
			break
		}
	}
	m.agents.Cursor, m.agents.CursorKey = i, rows[i].Key
}

// ---- keys ----

// handleAgentsKey handles a key in the Agents view. The bool is false when the
// key is not one of this view's, so the view keys (1 to 4, o, q) can have it.
func (m *State) handleAgentsKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	a := &m.agents
	if a.FoldPrefix { // the second key of za, zo or zc with vim mode off
		a.FoldPrefix = false
		m.foldKey(msg.String())
		return nil, true
	}
	if cmd, used := m.crewReplyKey(msg); used { // r on a blocked worker (agents_crew.go)
		return cmd, true
	}
	if cmd, used := m.answerKey(msg); used { // r and the option digits (answer.go)
		return cmd, true
	}
	if msg.String() == "enter" {
		if _, ok := m.CursorRow(); !ok && a.CursorKey != "" {
			m.host.SetNotice("The session under the cursor is gone")
			return nil, true
		}
	}
	switch msg.String() {
	case "j", "down":
		m.moveAgentCursor(1)
	case "k", "up":
		m.moveAgentCursor(-1)
	case "enter":
		return m.agentsEnter(), true
	case "c":
		return m.beginAgentPicker(), true
	case "z": // fold keys with vim mode off; vim mode handles z before this
		a.FoldPrefix = true
	case " ": // fold or open the row under the cursor, like za (agents_projects.go)
		if row, ok := m.CursorRow(); ok && row.Head {
			m.agentsFold("a")
		} else if ok && (row.WorkersGroup || row.FinishedGroup || isRemoteFoldLine(row)) {
			m.enterRow(row, true) // the same open-or-close Enter does on these lines
		} else {
			m.host.SetNotice("Space folds a project heading, the workers line or \"N finished\"; this row has nothing to fold")
		}
	case "esc": // put the agent shown beside Arbor back (agents_hide.go)
		return m.HideShown()
	case "D": // the right pane as a diff of the agent's worktree (agents_diff.go)
		return m.agentsDiff(), true
	case "a": // add the folder of an agent under Other as a project (a session you started yourself, in a folder that is no project's)
		return m.agentsAdopt(), true
	case "F", "J", "K", "L", "M", "S", "T", "H", "E", "C", "U", "V", "X", "Z", "I", "O": // an agent letter (agents_labels.go)
		return m.LabelKey(msg.String())
	default:
		return nil, false
	}
	return nil, true
}

// RunAction runs one of the Agents view's rare actions on the row under the
// cursor. They used to be single keys (d x v a m R); they now
// sit behind the ":" palette, which calls this with the action's name. The bool is
// false for a name this view does not have.
func (m *State) RunAction(name string) (tea.Cmd, bool) {
	switch name {
	case "adopt": // adopt an Other agent's folder as a project
		return m.agentsAdopt(), true
	case "mute":
		m.agentsToggleMute()
	case "review": // review a branch (review.go)
		return m.host.BeginReview(), true
	default:
		return nil, false
	}
	return nil, true
}

// agentsEnter is enter in the Agents view: open an Arbor node, or show a tmux
// agent beside Arbor.
func (m *State) agentsEnter() tea.Cmd {
	row, ok := m.CursorRow()
	return m.enterRow(row, ok)
}

// enterRow is agentsEnter on a given row (ok false means no row).
func (m *State) enterRow(row Row, ok bool) tea.Cmd {
	if ok && row.Session != nil {
		m.markSeen(row.Session.ID) // jumping to a lead: its workers' questions are seen (agents_crew.go)
	}
	switch {
	case !ok:
		return nil
	case isRemoteFoldLine(row): // a remote lead's workers or finished line: it only opens and closes (agents_machines.go)
		m.foldRemoteLine(row, "a")
		return nil
	case row.Remote != nil: // another machine's row or heading: never a local action
		return m.openRemote(row)
	case row.Head:
		return m.agentsEnterHeading(row)
	case row.ProjectID == RecentKey:
		m.agentsEnterRecord()
		return nil
	case row.FinishedGroup: // the "N finished" row opens and closes
		m.setFinishedOpen(row, !m.agents.FinishedOpen[row.LeadKey])
		return nil
	case row.WorkersGroup: // the "N workers" line opens and closes
		m.setWorkersOpen(row, !m.agents.CrewOpen[row.LeadKey])
		return nil
	case row.Worker:
		return m.agentsEnterWorker(row) // a worker can't be opened: its lead can
	case row.Worktree != "":
		m.host.SetNotice("A worker's folder: :review reviews its branch")
		return nil
	case row.NodeID != "":
		if row.State == StoppedByRestartWords {
			m.host.SetNotice("Stopped by a restart: w restores it, R restores every agent stopped this way")
		} else {
			m.host.SetNotice("Paused: w resumes it, P ships its branch")
		}
		return nil
	}
	if row.TmuxName != "" {
		return m.liveRow(row) // shows its real pane beside Arbor (live.go)
	}
	m.host.SetNotice("That's one of your own terminals, so Arbor leaves it alone")
	return nil
}

// ---- the selected session's details ----

// Selection is what the right pane is about: a Claude session, a Claude node,
// or both. In the Agents view it comes from the cursor.
type Selection struct {
	Session *claudecode.Session // nil if claude does not list it (yet, or any more)
	Node    *tree.Node          // nil for a session Arbor did not start
}

// CurrentSelection finds the Claude session the right pane is showing.
func (m *State) CurrentSelection() (Selection, bool) {
	switch m.host.View() {
	case common.ViewAgents:
		row, ok := m.CursorRow()
		if !ok || row.Session == nil {
			return Selection{}, false
		}
		return Selection{Session: row.Session, Node: m.host.ClaudeNodeFor(row.Session.ID)}, true
	default:
		// the other views have no selected Claude session
	}
	return Selection{}, false
}

// sessionByID finds a session in the last good list.
func (m *State) sessionByID(id string) *claudecode.Session {
	for i := range m.agents.Sessions {
		if m.agents.Sessions[i].ID == id {
			s := m.agents.Sessions[i]
			return &s
		}
	}
	return nil
}

// worktreeFor is the session's worktree folder, or "". For a session Arbor
// started it is built from the worktree name that was passed to Start. For
// any other it is the session's folder, when that is a worktree.
func (m *State) worktreeFor(s claudecode.Session, node *tree.Node) string {
	if node != nil && node.ClaudeWorktree != "" {
		return s.WorktreeDir(node.ClaudeWorktree)
	}
	marker := "/.claude/worktrees/"
	i := strings.Index(s.Cwd, marker)
	if i < 0 {
		return ""
	}
	rest := s.Cwd[i+len(marker):]
	name, _, _ := strings.Cut(rest, "/")
	if name == "" {
		return ""
	}
	return s.Cwd[:i+len(marker)] + name
}
