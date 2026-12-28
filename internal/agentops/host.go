package agentops

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Host is what the agentops engine needs from the shell, and nothing more. The
// shell implements it in internal/app/host_tree.go and gives it to Start. The
// State keeps it (the engine is a web of small functions that
// would otherwise all carry it as an argument), and a test passes a fake.
type Host interface {
	// ---- the shell's shared state ----

	// SetNotice replaces the one-off message in the status bar.
	SetNotice(text string)
	// Workspace is the Arbor home's store.
	Workspace() *workspace.Workspace
	// Project is the project this engine works on: for the engine of the keys,
	// the project of the agent, question, pane or answer it is handling now
	// (the shell points it there, the open project otherwise); for the poll's
	// engine of each project, the project of its tree.
	Project() workspace.Project
	// LogEvent writes one line to today's daily log.
	LogEvent(text string) error
	// LogSeen is LogEvent for a line about what the poll saw (an agent's
	// state change): every Arbor window with the project open sees the same
	// change, so only one of them writes it.
	LogSeen(text string)
	// Book is what the engine remembers in memory about this project's agent
	// nodes (state.go): one per project, shared by every engine that works on
	// that project's tree.
	Book() *Book
	// ProjectEngines is the agentops engine of every listed project whose tree
	// Arbor holds (one whose session file can't be read is left out), the
	// open project's first: R asks about and restores the agents a restart
	// stopped in all of them (restore.go).
	ProjectEngines() []*State
	// InProject runs fn on a project with that project's lock held and its
	// tree brought up to date with its file (one project's lock at a time),
	// so what fn decides is decided on what is saved; meanwhile the engine of
	// the keys works on that project (Project, Tree, Persist ... answer for
	// it). It returns "" when fn ran, or in plain words why it did not (the
	// project is held elsewhere, or its session file can't be read).
	InProject(id string, fn func()) string
	// HeldWhy says in plain words why a project is known to be held by
	// another window right now ("" when it is not known to be): R does not
	// offer its agents.
	HeldWhy(id string) string
	// ClaimRestore claims the restore of a conversation for this window, so
	// no other Arbor window restores the same agent meanwhile; release gives
	// it back. The error says in plain words why it can't be had.
	ClaimRestore(conversation string) (release func(), err error)
	// StartClaimed reports whether some Arbor window (this one included)
	// holds the claim ClaimRestore takes on key right now. A look only: it
	// never takes the claim, never waits, and never makes a claim fail.
	StartClaimed(key string) bool
	// ConversationCheck is what a resume asks right before it starts, off
	// the screen thread: whether a Claude process already has conversation
	// id (whatever its kind or parent), in plain words, "" when none does. It
	// also answers with a reason when the processes can't be read or one is
	// unclear: a resume then starts nothing.
	ConversationCheck() func(id, dir string) string

	// ---- the tree and its cursor ----

	// Tree is the tree of the project (Project).
	Tree() *tree.Manager
	// CursorNode is the node under the tree cursor.
	CursorNode() *tree.Node
	// SetCursor puts the tree cursor on a node.
	SetCursor(id string)
	// Persist saves the session file.
	Persist()

	// ---- settings and providers (from the Settings page) ----

	// SelectedProvider is the ID of the provider Arbor's own jobs use.
	SelectedProvider() string
	// EffectiveModel is the model in the settings for the selected provider.
	EffectiveModel() string
	// SummaryModel is the smaller model summaries use (decision
	// 108), "" to keep the selected provider's own.
	SummaryModel() string
	// ProviderModel and ProviderEffort are the model and effort saved for one
	// provider.
	ProviderModel(id string) string
	ProviderEffort(id string) string
	// BackendNotReady says in a few words why a backend can't run a turn now,
	// or "" when it can.
	BackendNotReady(id string) string

	// ---- the Agents view's sessions (through its exported methods) ----

	// AgentsPolled reports whether a poll of Claude Code's session list has
	// worked; AgentSessions is the last list.
	AgentsPolled() bool
	AgentSessions() []claudecode.Session
	// SessionByID is one session of that list, or nil.
	SessionByID(id string) *claudecode.Session
	// ForgetMiss and AddMiss count the polls in a row that did not list a
	// node's session; MissesToRemove is how many end the node.
	ForgetMiss(id string)
	AddMiss(id string) int
	MissesToRemove() int
	// WaitsToBeRecorded reports whether the agent Arbor just started under
	// this tmux name waits for its project's lock to have its whole record
	// written there: the sync makes no record of its own for it meanwhile.
	WaitsToBeRecorded(tmuxName string) bool
	// NameFree reports whether the record node of project may take the tmux
	// name: no other record of any project holds or keeps it (the name
	// table, tracking.NameBook; agent-tracking.md, "Names a record keeps").
	NameFree(name, project, node string) bool
	// TrackIndex is the one tracking rule applied to every listed project's
	// records and this poll's listings (internal/tracking): which record each
	// listed process is. The poll's sync reconciles the tree with it.
	TrackIndex() *tracking.Index

	// ---- the project's agents as nodes (agents.go) ----
	//
	// The Agents view stays the one place that knows what an agent is doing
	// and whether it may be typed into. The Tree asks it, through these, for
	// the agents of the open project and hands it the keys of the agent node
	// the cursor is on. Nothing about answering is decided in this package.

	// ProjectAgents lists the open project's agents (a lead before its
	// workers), by the Agents view's filing rule.
	ProjectAgents() []AgentEntry
	// ReviewTarget is the folder and branch of the review that is running or
	// whose findings are on screen; ok is false when there is none.
	ReviewTarget() (dir, branch string, running, ok bool)

	// ---- what an agent fold opens with (sidechat.go) ----

	// SideSource finds what a fold on the agent with this row key can open
	// with (a session to fork, the end of its transcript, at most maxTail
	// characters).
	SideSource(key string, maxTail int) SideSource
	// AgentIdentity says which agent is under a Codex row key now: its tmux pane
	// id and, when withThread, its thread id (reads files). ok is false when none
	// is listed.
	AgentIdentity(key string, withThread bool) (pane, thread string, ok bool)
	// SendToAgent types prefix+text into the agent with this row key through the
	// Agents view's answering path. The bool is false when it was refused (the
	// notice says why).
	SendToAgent(key, prefix, text string) (tea.Cmd, bool)
	// SendResult says whether msg is the result of a SendToAgent send (done) and,
	// if so, why it failed (err), nil when it worked.
	SendResult(msg tea.Msg) (done bool, err error)
	// StopStartedAgent stops the tmux agent Arbor started and recorded (session
	// name, pane id, pane pid), only that one, after a fold's merge worked. It
	// says in a few words what happened ("was stopped", "had already ended");
	// an error means nothing was stopped because the agent can't be confirmed
	// as the one Arbor started. It may block (call it from a command).
	StopStartedAgent(ctx context.Context, session, pane string, pid int) (string, error)
	// PutBackShown puts the agent in this pane back where it came from if it is
	// the one shown beside Arbor (same as Esc), and does nothing if it is not
	// shown. A pause calls it before StopStartedAgent. It may block.
	PutBackShown(ctx context.Context, pane string) error
	// PanesInFolder lists the tmux panes (as "session:pane") whose current
	// folder is dir or inside it, leaving out the pane except. A fold keeps a
	// worktree something is still working in. It may block.
	PanesInFolder(ctx context.Context, dir, except string) ([]string, error)
	// ResumeAgent starts a paused agent again in dir, continuing its own
	// session id (not a fork); for Codex id may be "" and the thread is found
	// from the folder. It returns the tmux session Arbor made, the pane id and
	// the pane's process id. It may block (call it from a command).
	// skip is whether Arbor started this very agent with the permission
	// prompts skipped (its own node's record); it is never looked up by name.
	ResumeAgent(ctx context.Context, runtime, id, dir, name string, skip bool) (session, pane string, pid int, err error)
	// StartNote is, for the session a resume just started an agent in, why
	// that is not the agent's own session ("the shell left in its pane is
	// busy"), "" when it is; handed out once (:restart's notice says it).
	StartNote(session string) string
	// ResumePaused is ResumeAgent for w on a paused agent: a Claude agent whose
	// conversation provably has no transcript starts fresh instead (fresh).
	ResumePaused(ctx context.Context, runtime, id, dir, name string, skip bool) (session, pane string, pid int, fresh bool, err error)
	// Identifier returns what reads, right after a start, the start time of
	// the process tmux gave the new pane ("" when ps could not read it) and
	// the tmux server it runs on ("" when tmux did not say). Call Identifier
	// on the screen thread; the function blocks briefly: call it from a
	// command, never from Update.
	Identifier() func(ctx context.Context, pid int) (start, server string)
	// TrackedNode is the record of the engine's project a listed session id
	// is bound to by the one tracking rule (internal/tracking), nil for none.
	TrackedNode(id string) *tree.Node
	// ProcessGone reports, from the last poll's ps read, whether the agent
	// process Arbor recorded (pid, and its start time when known) is no longer
	// running. known is false when that poll did not read it (restore.go).
	ProcessGone(pid int, start string) (gone, known bool)
	ProcessReader() func(pids []int) (starts map[int]string, asked map[int]bool)
	PaneReader() func(ctx context.Context) ([]TmuxPane, error)
	// RestartedProcessOf finds the live Claude process an agent Arbor started
	// runs as now, when the process its node recorded is gone: the one live
	// session card in the node's conversation (or the one it went on as by a
	// /clear) and folder, in a tmux pane, launched the way Arbor launches this
	// agent (its prompt file under this project's prompts folder, or its
	// --name). ok is false when there is none or more than one (restore.go,
	// repairStale).
	RestartedProcessOf(n *tree.Node) (p LiveProcess, ok bool)
	// TmuxServer is the start time of the tmux server Arbor's agents run on, as
	// the last poll read it ("" when no server was running). known is false when
	// tmux could not be asked.
	TmuxServer() (start string, known bool)
	// RestoreRefusal says why no restore can start now ("" when one can).
	RestoreRefusal() string
	// RestoreAgent brings back an agent stopped by a restart: claude --resume
	// in its folder under its own name, reusing the leftover shell session only
	// when it is provably empty. It may block (call it from a command).
	RestoreAgent(ctx context.Context, spec RestoreSpec) (RestoreResult, error)
	// NoteRestarted tells the Agents view a restored agent was started, as a
	// start would (its "starting" row, its skip tag).
	NoteRestarted(spec RestoreSpec, res RestoreResult)
	// AgentDeleted tells the Agents view that d is taking an agent off the list
	// (its project, nodeID, its row key and its session id, "" when it has
	// none): the
	// cursor moves to a neighbour and the session is dropped at once, so an
	// answer of a poll that began before the delete can't bring it back.
	AgentDeleted(project, nodeID, key, sessionID string)
	// OutsideForkRefusal says why an agent Arbor did not start can't be forked
	// now (it is busy, or its process is not the one Arbor adopted), "" when it
	// may be, and always "" for any other node. It reads one card and runs ps.
	OutsideForkRefusal(n *tree.Node) string
	// OutsideStopRefusal says why w must not ask to stop an adopted agent now
	// (not the process Arbor recorded, or two live sessions share its
	// conversation), "" when it may.
	OutsideStopRefusal(n *tree.Node) string
	// OutsideStop sends SIGTERM to the Claude process of an adopted agent after
	// checking that pid still started at start, and waits for it to end. It
	// never touches the tmux pane. It may block (call it from a command).
	OutsideStop(ctx context.Context, pid int, start string) error
	// LaunchOf reads how a Claude process was launched (its exact argument
	// list) so a restart can keep the flags; the reason is "" when it was read
	// and every flag can be kept.
	LaunchOf(pid int, start string) (RestartLaunch, string)
	// BackgroundCommands lists the short names of the commands still running in
	// the background under the Claude process pid (they die with the agent).
	// The reason is "" when it could be read; otherwise Arbor can't tell.
	BackgroundCommands(pid int) (names []string, why string)
	// ResumeKeeping starts an adopted agent again with those flags and, once
	// the old session has closed, under the name it had.
	ResumeKeeping(ctx context.Context, id, dir, name string, l RestartLaunch) (session, pane string, pid int, err error)
	// OwnTmuxSession is the tmux session Arbor runs in ("" when unknown).
	OwnTmuxSession() string
	// RestartRows lists every agent of every project with what :restart needs
	// to judge it (restartall.go).
	RestartRows() []RestartRow
	// EditText opens text in the editor; done turns what comes back into the
	// message the State handles.
	EditText(text string, done func(text string, err error) tea.Msg) tea.Cmd
}

type TmuxPane struct {
	Session string
	Pane    string
	PID     int
}

// AgentEntry is one agent of the open project as the Agents view lists it.
// It is the Agents view's TreeEntry, copied across by the shell.
type AgentEntry struct {
	Key       string // the Agents view's row key
	ParentKey string // a worker's lead; "" for an agent
	Worker    bool
	Runtime   string // tree.RuntimeClaude or tree.RuntimeCodex
	ID        string // session id (Claude), tmux name (Codex), "" before listed
	Name      string
	State     string // "working", "needs-you", "idle", "done", ... or ""
	Worktree  string // the folder it works in, "" when unknown
	TmuxName  string
	// An agent Arbor did not start (agentsview.TreeEntry has the same fields).
	// For an agent Arbor started that is listed in a tmux pane, PID, ProcStart,
	// SessionID, Cwd, Pane and PanePID are filled too, with Outside false.
	Outside     bool
	PID         int
	ProcStart   string
	SessionID   string
	Cwd         string
	Pane        string
	PanePID     int
	PaneStart   string
	TmuxSession string
	Branch      string
	StartedHere bool
	StartedPane string
	StartedPID  int
	// StartedStart and StartedServer are that process's start time and tmux
	// server, as read right after the start ("" when not read).
	StartedStart, StartedServer string
	StartedConv                 string
	StartedSkip                 bool
	StartedSkipChosen           bool
	StartedModel                string
	StartedDir                  string
	// The identity it was started with and its effort and permission mode
	// ("" for a plain start).
	StartedRole, StartedEffort, StartedPermission string
	// StartedFlags are the owner's extra flags it was started with ("" for none).
	StartedFlags              string
	StartedLost, SessionFlags string
	// StartedAsked is the name the start was asked to take (tree.Node.AskedName),
	// "" when this window's start record does not know it.
	StartedAsked string
	// SessionBegan is when the tmux session of an agent of a program tracked
	// by its row key was created: a conversation its record learns from its
	// program's own files began after it (learnConversations).
	SessionBegan time.Time
	// StartedReport is the report this window's start gave that very pane
	// and process, zero when it gave none (followReport).
	StartedReport   tmuxdesk.Report
	ListedPane      string
	ListedPanePID   int
	ListedPaneStart string
	ListedPaneArgv  []string
	RunsConv        string
	Below           tracking.Pane
	Proven          tracking.ProvenStart
	Marked          tracking.Pane
	LiveModel       string
	LiveModelAt     time.Time
	LiveConv        string
	LiveConvBegan   time.Time
	LiveReadAt      time.Time
	ByHand          bool
	StartedFrom     string
	ShownModel      string
	ShownPID        int
	ShownUnsent     bool
	TellsSwitch     bool
	SwitchedTo      string
	SwitchedAt      time.Time
	ShownConv       string
	ShownConvFrom   string
	ShownConvPID    int
}

// RestartRow is one listed agent with the facts :restart needs. It is the
// Agents view's RestartRow, copied across by the shell.
type RestartRow struct {
	Key            string
	Name           string
	ProjectID      string
	Project        string
	Runtime        string
	Worker         bool
	LeadKey        string // a worker's lead's row key (planRestartAll)
	State          string
	NodeRow        bool
	Startup        bool
	OwnHost        bool
	LiveWorkers    int  // crew workers still running (a lead with any is left alone)
	CrewUnreadable bool // Arbor knows it could not read this lead's workers
	ListID         string
	SessionID      string
	Cwd            string
	TmuxName       string
	Pane           string
	PID            int
	ProcStart      string
	Outside        bool
	NotIdle        string
	Unread         bool
	Ends           bool
	Elsewhere      error
}

// LiveProcess is a running agent process as a record holds it: its tmux
// session and pane, its pid and its start time (ps lstart form, UTC). It is
// the Agents view's LiveProcess.
type LiveProcess struct {
	Session string
	Pane    string
	PID     int
	Start   string
}

// RestartLaunch is how an agent was launched besides --resume (the Agents
// view's RestartLaunch).
type RestartLaunch struct {
	Model      string
	PromptFile string
	Permission string
	Skip       bool
	Args       []string
	Flags      []string // the owner's own words, carried over as extra flags
	Lost       []string
}
