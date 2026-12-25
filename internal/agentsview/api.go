package agentsview

import (
	"context"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the outside of the Agents view: what the shell calls to give it
// keys, messages and a place on screen, and what the shell and the agentops package may
// ask of it. Nobody outside this package reads the State's fields.

// ---- the shell's side: life cycle, keys, messages, drawing ----

// Start registers the listeners (notify, history, in that order). The shell
// calls it once, from New.
func (m *State) Start(h Host) {
	m.host = h
	m.registerAgentListeners()
}

// StartPolling is the Agents view's part of Init: the first poll of Claude
// Code's session list (nil when claude is off).
func (m *State) StartPolling() tea.Cmd { return m.StartClaude() }

// AfterUpdate is what the view adds to the end of every Update: the
// notifications and history records that were queued. The order matters, so
// they stay together here.
func (m *State) AfterUpdate() tea.Cmd {
	m.syncRoles()
	m.RefreshNameClaims()
	m.syncTeamSetting() // a start reads it from its goroutine (agents_team.go)
	m.showRoleNote()
	return tea.Batch(m.FlushNotify(), m.FlushHistory(), m.FlushHooks())
}

// AfterKey is what the view adds after every key press: the key may have moved
// to another Claude session, so read its last message.
func (m *State) AfterKey() tea.Cmd {
	return m.fetchPreviewIfNew()
}

// Update handles the messages that belong to the Agents view and the Claude
// Code sessions. The bool is false for any other message. (claudeStartedMsg is
// the Tree's: starting a session makes a node.)
func (m *State) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	// Answers from the claude program (polls, outputs).
	case ClaudePollMsg, ClaudeTickMsg, PollWaitMsg,
		AgentStartedMsg, PromptSentMsg, PreviewMsg, TrustProbeMsg:
		cmd := m.handleClaudeMsg(msg)
		if _, poll := msg.(ClaudePollMsg); poll {
			m.notesTidy() // notes whose record is gone go; a moved record takes its own (diff_notes.go)
		}
		return cmd, true
	case branchSizeMsg: // an agent branch's size check is done (agents_branch.go)
		return m.handleBranchSize(msg), true
	case branchSnapshotMsg: // an agent branch's snapshot is done (agents_branch.go)
		return m.handleBranchSnapshot(msg), true
	case DiffMsg: // a diff read for the right pane is done (agents_diff.go)
		return m.handleDiff(msg), true
	case listedModelsMsg:
		m.handleListedModels(msg)
		return nil, true
	case whereReadyMsg: // the base branch for the where question was found
		if cmd, remote := m.remoteWhereReady(msg); remote {
			return cmd, true
		}
		return m.handleWhereReady(msg), true
	case remoteStartReadyMsg:
		return m.handleRemoteStartReady(msg), true
	case AnswerDoneMsg, ReplyProbeMsg, ReplyDoneMsg, ReplyWaitingMsg, AnswerAllScanMsg, AnswerAllDoneMsg: // answering an agent (answer.go, answer_all.go)
		cmd := m.handleAnswerMsg(msg)
		m.notesAfterReply(msg) // the notes of a diff, when they were the reply (diff_notes_send.go)
		return cmd, true
	case mailDropsMsg:
		return m.handleMailDrops(msg), true
	case mailDropsPosted:
		return m.handleMailDropsPosted(msg), true
	case mailDropPosted:
		return m.handleMailDropPosted(msg), true
	case heldMsg: // a held message was read, held, dropped or sent (held.go)
		m.saveTaken(msg)
		if cmd, notes := m.notesHeldResult(msg); notes { // the notes of a diff being held (diff_notes_send.go)
			return cmd, true
		}
		return m.handleHeld(msg), true
	case notesReadMsg: // the look before the notes of a diff are sent (diff_notes_send.go)
		return m.handleNotesRead(msg), true
	case turnUndoMsg: // an undo of a turn was planned or done (turns_undo.go)
		return m.handleTurnUndo(msg), true
	case TeamDescribedMsg: // the model described an agent for the team file (agents_team.go)
		m.handleTeamDescribed(msg)
		return nil, true
	case workersLookedMsg:
		m.handleWorkersLooked(msg)
		return nil, true
	case NewAgentEditedMsg: // the editor closed on a new agent's file (agents_newagent.go)
		return m.handleNewAgentEdited(msg), true
	case worktreesReadMsg: // :worktrees counted the changed files (agents_worktrees.go)
		m.handleWorktreesRead(msg)
		return nil, true
	case SpecialistMarkedMsg: // an approved specialist's outcome was written (agents_specialists.go)
		m.handleSpecialistMarked(msg)
		return nil, true
	case HistoryDoneMsg: // a finished agent was written to the history (agents_history.go)
		m.HandleHistoryDone(msg)
		return nil, true
	case HookDoneMsg: // an event hook ended (hooks.go)
		m.handleHookDone(msg)
		return nil, true
	case viewerTickMsg: // the watch on an open viewer (agents_viewer.go)
		return m.handleViewerTick(), true
	case viewerStateMsg:
		return m.handleViewerState(msg), true
	case PutBackRequestMsg: // another computer opened the agent shown beside Arbor (agents_hide.go)
		return m.handlePutBackRequest(msg), true
	}
	return nil, false
}

// HandleKey gives a key to the Agents view. The bool is true when it used it.
func (m *State) HandleKey(msg tea.KeyMsg) (tea.Cmd, bool) { return m.handleAgentsKey(msg) }

// Detail draws the right pane; List draws the left one.
func (m *State) Detail(width, height int) string { return m.agentsDetail(width, height) }

// PickerOpen reports whether the c picker has the keyboard; PickerView is
// what it draws; HandlePickerKey (agents_picker.go) takes its keys.
func (m *State) PickerOpen() bool           { return m.agentPickerOpen() }
func (m *State) PickerView() ui.AgentPicker { return m.pickerView() }

// Fold is za, zo and zc ("a", "o", "c") on the project the cursor is in.
func (m *State) Fold(op string) { m.agentsFold(op) }

// MoveCursor moves the Agents cursor to the next selectable row in a
// direction (+1 or -1), skipping headings.
func (m *State) MoveCursor(delta int) { m.moveAgentCursor(delta) }

// Motions is the Agents list for the vim motions: the selectable rows
// (headings are skipped). Jump puts the cursor on the n-th of them.
type Motions struct {
	Size   int
	Cursor int // index among the selectable rows, -1 for none
	Jump   func(n int)
	Label  func(n int) string
}

// SelectableRows describes the selectable rows for the vim motions.
func (m *State) SelectableRows() Motions {
	all := m.AgentRows()
	var rows []int
	for i, r := range all {
		if r.Selectable() {
			rows = append(rows, i)
		}
	}
	cursor, at := -1, m.CursorIndex(all)
	for n, i := range rows {
		if i == at {
			cursor = n
		}
	}
	return Motions{
		Size:   len(rows),
		Cursor: cursor,
		Jump:   func(n int) { m.agents.Cursor, m.agents.CursorKey = rows[n], all[rows[n]].Key },
		Label:  func(n int) string { return all[rows[n]].Name + " " + all[rows[n]].Title },
	}
}

// EnableClaude, EnableDesk and EnableNotify (and StopClaude) turn the view's
// outside programs on. They are in agents.go, agents_desk.go and notify.go.

// RowInfo is the row under the Agents cursor, as much of it as the review
// action needs to pick a folder.
type RowInfo struct {
	Worktree string // a worker's worktree row
	Session  *claudecode.Session
	TmuxName string
	PaneDir  string // the folder a Codex pane works in
}

// BranchOf is the worktree, branch and base Arbor recorded for the agent with
// this row key, when it has a worktree of its own.
func (m *State) BranchOf(key string) (tree.BranchInfo, bool) {
	n, info := m.branchNodeFor(key)
	return info, n != nil
}

// SelectedRow is the row under the Agents cursor.
func (m *State) SelectedRow() (RowInfo, bool) {
	row, ok := m.CursorRow()
	if !ok {
		return RowInfo{}, false
	}
	return RowInfo{Worktree: row.Worktree, Session: row.Session, TmuxName: row.TmuxName, PaneDir: row.PaneDir}, true
}

// ---- Home's and the Tree's side: reading what the poll found ----

// OwnSession is the tmux session Arbor runs in, "" outside tmux.
func (m *State) OwnSession() string { return m.agents.OwnSession }

// OwnPane is the tmux pane Arbor runs in, "" outside tmux or when tmux did not
// say. Arbor never types into it; other panes of its session are agents like
// any other.
func (m *State) OwnPane() string { return m.ownPane() }

// Desk is the tmux helper, nil until EnableDesk gives it one.
func (m *State) Desk() *tmuxdesk.Desk { return m.desk }

// Claude is the claude client; Polled says whether a poll has worked at least
// once.
func (m *State) Claude() *claudecode.Client { return m.claude }
func (m *State) Polled() bool               { return m.agents.Polled }
func (m *State) Listing() bool              { return m.agents.Polling }

// Sessions is the last list of Claude Code sessions that worked.
func (m *State) Sessions() []claudecode.Session { return m.agents.Sessions }

// SessionByID finds a session in the last good list, or nil.
func (m *State) SessionByID(id string) *claudecode.Session { return m.sessionByID(id) }

// ListedProcess is the tmux session ("" when it runs in none), the pane, the
// process and its start time ("" when not read) of a listed Claude session,
// for telling it apart from the agent a record stands for (the tracking rule, internal/tracking Binds).
func (m *State) ListedProcess(id string) (tmuxName, pane string, pid int, start string) {
	if s := m.sessionByID(id); s != nil {
		pid = s.PID
	}
	return m.agents.TmuxNames[id], m.agents.TmuxPanes[id], pid, m.agents.restore.starts[id]
}

// WorktreeFor is the folder of the worktree a session works in, "" for none.
func (m *State) WorktreeFor(s claudecode.Session, node *tree.Node) string {
	return m.worktreeFor(s, node)
}

// PollNow returns a command that lists the sessions, or nil when it should
// not.
func (m *State) PollNow() tea.Cmd { return m.pollNow() }

// AcceptAgentName takes the typed tmux session name and starts the agent.
func (m *State) AcceptAgentName(text string) tea.Cmd { return m.acceptAgentName(text) }

// AcceptNewAgentName takes the name typed for "New agent..." (it makes the
// role and opens the editor).
func (m *State) AcceptNewAgentName(text string) tea.Cmd { return m.acceptNewAgentName(text) }

// ---- the Tree's side: the Claude nodes and the question that starts one ----

// Prompt is the question that starts a Claude Code session or an agent. The
// pointer is into the State, so the shell's changes stick.
func (m *State) Prompt() *Prompt { return &m.agents.Prompt }

// PromptOpen reports whether a question has the keyboard.
func (m *State) PromptOpen() bool { return m.agents.Prompt.Stage != StageNone }

func (m *State) QuestionOpen() bool {
	return m.agents.Prompt.Stage != StageNone && m.agents.Prompt.Stage.IsQuestion() || m.AnswerAllOn() || m.agents.Notes.askDrop
}

// ClosePrompt puts the question away.
func (m *State) ClosePrompt() {
	m.agents.Prompt.Stage = StageNone
	m.agents.Prompt.agent = nil
	m.agents.Prompt.Header = ""
	m.agents.Prompt.branch = nil
	m.agents.Prompt.Input.Blur()
}

// OnStartupPromptNode reports whether the agent node of tree t that a miss
// key belongs to (its Claude session id or its row key) is an agent Arbor
// started whose pane shows a startup question (the trust dialog or Code
// Mode). Such an agent has no conversation to list until it is answered, so
// a poll that does not list it is no miss: it is kept, not dropped. The shell
// counts the misses, per project (internal/app/stores.go).
func (m *State) OnStartupPromptNode(t *tree.Manager, id string) bool {
	if t == nil || id == "" {
		return false
	}
	for _, n := range ui.AllNodes(t) {
		if n.ID != id && n.ClaudeID != id && n.LiveKey != id {
			continue
		}
		name := n.Process.TmuxSession
		if name == "" && n.WorktreeBranch != "" { // the session is named after the branch (agentName)
			name = tmuxdesk.SanitizeName(strings.TrimPrefix(n.WorktreeBranch, "arbor/"))
		}
		if m.OnStartupPrompt(name) {
			return true
		}
	}
	return false
}

// ---- the other shell files that still look at the agents ----

// UseLiveSidebar replaces the live view; the shell's tests give it a
// stand-in that records what was asked of it.
func (m *State) UseLiveSidebar(s liveSidebar) { m.sidebar = s }

// BorderLookCmd is the command that gives the shown agent's tmux border (and
// the borders to come) the quiet line colour and the accent of the palette in
// use. It is nil when there is no live view that takes colours. It runs off
// the UI goroutine because tmux calls take a moment.
func (m *State) BorderLookCmd(line, accent string) tea.Cmd {
	s, ok := m.sidebar.(interface {
		SetBorderLook(ctx context.Context, look tmuxdesk.BorderLook) error
	})
	if !ok || s == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
		defer cancel()
		s.SetBorderLook(ctx, tmuxdesk.BorderLook{Line: line, Accent: accent})
		return nil
	}
}

// ReloadNotifyConfig re-reads notify.json (the live notifier follows at once).
func (m *State) ReloadNotifyConfig() { m.reloadNotifyConfig() }

// TmuxRefusalFor says why an agent can't start now, or "".
func (m *State) TmuxRefusalFor(program string) string { return m.tmuxRefusalFor(program) }

// ---- for the shell's integration tests ----
//
// The tests in internal/app run the whole program and sometimes look at (or
// set up) what the view remembers. These hand them the inner state; nothing in
// production code uses them.

// Inner is everything the Agents view and its polling loop remember.
func (m *State) Inner() *agentsState { return &m.agents }

// History and Notify are the history and the notifications' state.
func (m *State) History() *historyState { return &m.history }
func (m *State) Notify() *notifyState   { return &m.notify }

// Listeners are the functions told what happened to the agents after a poll.
func (m *State) Listeners() []common.AgentListener { return m.onAgentEvents }

// RegisterListeners registers the notify and history listeners (Start
// does it too).
func (m *State) RegisterListeners(h Host) {
	m.host = h
	m.registerAgentListeners()
}

// AddListener adds a listener after the two the view registers.
func (m *State) AddListener(fn common.AgentListener) { m.onAgentEvents = append(m.onAgentEvents, fn) }

// FoldPrefixPending reports whether a z was pressed (vim mode off) and the
// view is waiting for the second key of the chord. Tests use it to tell a
// chord's first key from a key that did something.
func (m *State) FoldPrefixPending() bool { return m.agents.FoldPrefix }
