package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/procgroup"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/setupscan"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is where the shell and the agentops engine (agent nodes: folds, ship,
// pause, restart, delete, restore) meet. The
// engine lives in internal/agentops. Here
// are the Host it asks questions of (treeHost), the shell's switches that call
// into it, one function per switch, and the few wrappers other shell files
// still use by their old names (persist, requestFor, startRun and so on).

// treeFields is everything the agentops engine keeps in the Model (embedded there).
type treeFields struct {
	tv agentops.State // the agentops engine: folds, ship, pause, restart, delete, restore

}

// treeNew runs in New: give the agentops engine its Host.
func (m *Model) treeNew() {
	m.tv.Start(treeHost{m})
	// b on an agent: the branch is made in the agent's own project, the one the
	// engine of the keys works on while it handles the key (keyStore).
	m.tv.AgentBranchHook = func(parent *tree.Node) tea.Cmd { return m.agents.BeginAgentBranch(m.keyStore().proj, parent) }
	m.tv.ProgramMissing = func(k programs.Kind) string { return m.agents.ProgramMissing(k) }
	m.tv.StartAgainRefusal = func(n *tree.Node) string { return m.agents.StartAgainRefusal(n) }
	m.tv.StartUnderWay = func() bool { return m.agents.StartBusy() }
}

// treeAfterKey is what the Tree group adds after every key press: a review
// that was started or closed moves under (or away from) its worker.
func (m *Model) treeAfterKey() tea.Cmd {
	m.tv.SyncReview()
	return nil
}

// treeQuit stops the model calls and workers that are still running.
func (m *Model) treeQuit() { m.Shutdown() }

// Shutdown stops everything Arbor has started and saves the session. It is safe to call more than once. The Arbor binary calls it
// after the program ends, however it ended, because Setpgid puts worker
// commands in their own process groups: the terminal's own signals never
// reach them, so they must be cancelled explicitly.
func (m *Model) Shutdown() {
	m.ownCmdsQuit() // first: the person's own commands still running end, each whole process group, whatever a later step waits on (owncmds.go)
	m.quitTextsShutdown()
	m.agents.SettleSignIn(quitHoldWait)
	pauseWarn := m.pauseShutdown()                    // a pause under way ends as a paused record before Arbor goes (pause_project.go)
	m.startsShutdown()                                // and a w resume under way as a resumed (or still paused) one (resume_quit.go)
	m.reviewQuit()                                    // an open review stops with Arbor
	m.stopCodexUsage()                                // a running Codex usage read ends with Arbor
	procgroup.StopAll()                               // and every review, check and read still running, each whole process group, and no new one starts (procgroup)
	m.saveErr = m.saveOnQuit()                        // under the project's lock, like every save (projectlock.go)
	if pauseWarn = m.pauseQuitWarn; pauseWarn != "" { // said on the way out with the save's own problems, every time Shutdown runs
		m.saveErr = errors.Join(m.saveErr, errors.New(pauseWarn))
	}
	if m.startQuitWarn != "" {
		m.saveErr = errors.Join(m.saveErr, errors.New(m.startQuitWarn))
	}
	m.updateShutdown()
	m.waitClear()          // the status note is for a running Arbor only
	m.releaseLogRole()     // another window may write the project's poll lines now
	m.closeShutdown()      // this window's close claims go back, whatever way Arbor ends (close_quit.go)
	m.releaseStartClaims() // and its start claims, a resume still under way or not (agentops startclaim.go)
	m.agents.StopHooks()   // a hook still running is killed with Arbor, never left behind (agentsview/hooks.go)
}

// persist saves the session after a change, under the project's lock: the
// one the message being handled holds (projectlock.go).
func (m *Model) persist() {
	m.trackStale() // a record was written (tracking.go)
	if err := m.saveTree(); err != nil {
		// Kept in its own field (not m.notice, which every key press clears)
		// so the warning stays on screen until a later save works.
		m.saveNotice = "Save failed: " + err.Error()
		return
	}
	m.saveNotice = ""
}

// cursorNode returns the node under the tree cursor.
func (m *Model) cursorNode() *tree.Node {
	return m.visibleNodes()[m.cursorRow()]
}

// ---- the old names other shell files use ----
//
// review.go, projects.go, update_nav.go, model.go and
// the Agents adapter still call these by their old names. Each is one line
// into the agentops engine; the group that moves the file calls the State directly
// and deletes the wrapper.

// startTimeout limits how long starting an agent may take.
const startTimeout = agentops.StartTimeout

// The plain-words problems when a CLI provider is selected but not installed.
var (
	errClaudeMissing = agentops.ErrClaudeMissing
	errCodexMissing  = agentops.ErrCodexMissing
)

// factory builds a provider with the agentops engine's factory, which a test may
// replace (review.go builds the reviewer's provider with it).
func (m *Model) factory(providerID, model, effort string) (llm.Provider, error) {
	return m.tv.Factory(providerID, model, effort)
}

func (m *Model) claudeNodeFor(id string) *tree.Node { return m.tv.ClaudeNodeFor(id) }
func startFailureFor(what string, err error) string {
	return agentops.StartFailureFor(what, err)
}

// ---- the questions that start an agent ----
//
// The questions asked before an agent starts (its tmux session name, what a
// branch should do first) are the Agents view's Prompt (agentsview.Prompt): it
// has its own text input. The questions themselves are run here, because the
// Prompt is the Agents view's type and the agentops engine may not import it.

// keysPrompt is the stop or delete question for the bottom line, read in the
// project of the agent it is about.
func (m *Model) keysPrompt() string {
	out := ""
	m.keysLook(m.tv.FlowProject(), func() { out = m.tv.StopPrompt() })
	return out
}

// keysAnswer is a key of the open question or pane (stop, delete, fold, ship,
// pause), handled in the project of the agent it is about, under that
// project's lock (keysIn). When the lock can't be had only Esc goes through
// (it changes nothing: the question closes); any other key does nothing and
// says why.
func (m *Model) keysAnswer(msg tea.KeyMsg, fn func() tea.Cmd) tea.Cmd {
	p := m.tv.FlowProject()
	if p == "" || p == m.project.ID {
		return fn()
	}
	var cmd tea.Cmd
	why := m.keysIn(p, func() { cmd = fn() })
	switch {
	case why == "":
		return cmd
	case msg.String() == "esc":
		m.keysLook(p, func() { cmd = fn() })
		return cmd
	}
	m.notice = why + ", so " + msg.String() + " did nothing (Esc closes the question)"
	return nil
}

// claudePromptOpen reports whether a question has the keyboard.
func (m *Model) claudePromptOpen() bool { return m.agents.PromptOpen() }

// nameQuestionOpen is true while the session name is asked for: the box that
// takes the picker's place shows it, not the bottom line.
func (m *Model) nameQuestionOpen() bool {
	return m.agents.PromptOpen() && m.agents.Prompt().Stage == agentsview.StageAgentName
}

func (m *Model) nameQuestionView() ui.NamePrompt {
	view := m.agents.NamePromptView()
	view.Notice = m.notice
	return view
}

// claudePromptView is the text for the status bar while a question is open
// (or while the first press of enter waits for the second).
func (m *Model) claudePromptView() string {
	a := &m.agents
	switch {
	case a.ProjectAskOn():
		return a.ProjectAskQuestion(m.width)
	case m.tv.RestorePending(): // R: "Restore N agents? y/n" (agentops/restore.go)
		return m.tv.RestorePrompt()
	case m.tv.StopPending():
		return m.keysPrompt()
	case a.PromptOpen() && a.Prompt().Stage.IsQuestion():
		return a.Prompt().Question
	case m.nameQuestionOpen():
		return ""
	case a.PromptOpen():
		return a.Prompt().Input.View()
	case m.tv.ConfirmOpen():
		return m.tv.ConfirmHint() // a pane that only works leaves the bottom line to the notice and the keys
	}
	return ""
}

// openClaudePrompt shows one of the questions.
func (m *Model) openClaudePrompt(stage agentsview.PromptStage, initial string) tea.Cmd {
	p := m.agents.Prompt()
	if p.Stage == agentsview.StageNone {
		p.ParentID = m.tv.NonLiveFrom(m.cursorNode().ID) // under the node the cursor is on (a worker or review is never saved, so under what holds it)
	}
	p.Stage = stage
	label := ""
	switch stage {
	case agentsview.StageAgentName:
		label = m.agents.AgentNameLabel()
	case agentsview.StageNewAgentName:
		label = "New identity name: "
	case agentsview.StageBranchInstruction:
		label = "What should the branch do first? "
	case agentsview.StageNone, agentsview.StageWhere, agentsview.StageLeadSwap:
		// the first stages keep the default label
	}
	p.Input = ui.NewInput()
	p.Input.Prompt = label
	p.Input.SetValue(initial)
	m.nameSuggested = stage == agentsview.StageAgentName && initial != ""
	m.fitPromptWidth()
	return p.Input.Focus()
}

// closeClaudePrompt puts the question away.
func (m *Model) closeClaudePrompt() {
	m.agents.ClosePrompt()
}

// handleClaudePromptKey handles keys while a question is open: Esc cancels,
// Enter accepts, anything else is typed.
func (m *Model) handleClaudePromptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.agents.Prompt()
	if p.Stage.IsQuestion() { // a question with no text box
		return m, m.agents.AnswerQuestion(msg.String())
	}
	switch msg.String() {
	case "esc":
		m.closeClaudePrompt()
		return m, nil
	case "enter", "ctrl+f":
		if p.Stage == agentsview.StageAgentName && m.agents.NameQuestionWarning() != "" && !m.nameWarnShown {
			m.notice = nameWarningCut
			return m, nil
		}
	}
	switch msg.String() {
	case "enter":
		return m, m.acceptClaudePrompt(strings.TrimSpace(p.Input.Value()))
	case "ctrl+f": // the name question: start in the project folder, not a new worktree
		if p.Stage == agentsview.StageAgentName {
			if text := strings.TrimSpace(p.Input.Value()); text != "" {
				return m, m.agents.AcceptAgentNameInFolder(text)
			}
		}
	}
	if m.nameSuggested && p.Stage == agentsview.StageAgentName {
		m.nameSuggested = false
		if (msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace) && !msg.Alt {
			p.Input.SetValue("")
		}
	}
	var cmd tea.Cmd
	p.Input, cmd = p.Input.Update(msg)
	return m, cmd
}

const nameWarningCut = "Not started: OpenCode's warning does not fit on the screen. Make the window larger, then press Enter again"

// acceptClaudePrompt takes the typed text of the open question.
func (m *Model) acceptClaudePrompt(text string) tea.Cmd {
	p := m.agents.Prompt()
	if text == "" {
		if p.Stage == agentsview.StageAgentName || p.Stage == agentsview.StageNewAgentName || p.Stage == agentsview.StageBranchInstruction {
			m.notice = "Type a short name, or Esc to cancel" // the question stays open
			return nil
		}
		m.closeClaudePrompt()
		return nil
	}
	if p.Stage == agentsview.StageBranchInstruction {
		return m.agents.AcceptBranchInstruction(text)
	}
	if p.Stage == agentsview.StageAgentName {
		return m.agents.AcceptAgentName(text)
	}
	if p.Stage == agentsview.StageNewAgentName {
		return m.agents.AcceptNewAgentName(text)
	}
	m.closeClaudePrompt()
	return nil
}

// ---- the Host: what the agentops engine asks of the shell ----

// treeHost is the Model as the engine of the keys sees it (agentops.Host).
// What belongs to one project (its project, tree, cursor, saves, daily-log
// lines, misses and Book) it answers for the project that engine works on now
// (at, keyStore): the agent's own, whichever project is open.
type treeHost struct{ m *Model }

// at is the Host of the project the engine of the keys works on now.
func (h treeHost) at() storeHost { return storeHost{h, h.m.keyStore()} }

func (h treeHost) SetNotice(text string)           { h.m.notice = text }
func (h treeHost) Workspace() *workspace.Workspace { return h.m.ws }
func (h treeHost) Project() workspace.Project      { return h.at().Project() }
func (h treeHost) LogEvent(text string) error      { return h.at().LogEvent(text) }
func (h treeHost) LogSeen(text string)             { h.at().LogSeen(text) }

// releaseStartClaims gives back every start claim this window holds, in
// every project's Book.
func (m *Model) releaseStartClaims() {
	if m.projectStore != nil {
		m.projectStore.book.ReleaseStartClaims()
	}
	for _, s := range m.stores {
		s.book.ReleaseStartClaims()
	}
}

// ConversationCheck is the look a resume makes right before it starts
// (setupscan.ConversationHolder: the setup moves' own process rules, so a
// headless claude -p or one started inside another claude counts too).
func (h treeHost) ConversationCheck() func(id, dir string) string {
	ask := h.AskConversation()
	return func(id, dir string) string {
		why, _ := ask(id, dir)
		return why
	}
}

func (h treeHost) AskConversation() func(id, dir string) (string, agentops.Refusal) {
	userHome, home := h.m.userHome, h.m.ws.Home()
	return func(id, dir string) (string, agentops.Refusal) {
		why, held := conversationHolder(userHome, home, id, dir)
		switch {
		case why == "":
			return "", agentops.NoRefusal
		case held:
			return conversationRefusal(why, held), agentops.ConversationRuns
		}
		return conversationRefusal(why, held), agentops.ConversationUnclear
	}
}

var _ agentops.ConversationAsker = treeHost{}

const (
	conversationCantRuleOut = "can't be ruled out"
	conversationAskAgain    = "Press w again in a moment" // a claude just starting has its session file within seconds
)

// conversationRefusal is the refusal for a conversation a process holds (held)
// or may hold (why says what could not be ruled out).
func conversationRefusal(why string, held bool) string {
	s := agentops.ConversationAlreadyRuns + " or " + conversationCantRuleOut + " (" + common.CleanLine(why, 200) + "); nothing was started"
	if held {
		return s + ". " + conversationRunsAdvice
	}
	return s + ". " + conversationAskAgain
}

// conversationRunsAdvice is what the refusal says when a process has the
// conversation. That process may be the agent itself, started by a window
// that quit before it wrote the record: it then runs in its own folder and
// conversation, and its other row (adopted as started outside Arbor) is it.
// Nothing needs starting, and every way to start it again today leaves a
// second record that later puts it under NAME-2 (ending it and pressing w
// was tried: the resume lands as NAME-2), so the advice is to start
// nothing. Folding the two records into one is tracking's (a follow-up).
const conversationRunsAdvice = "If that process is this agent itself (say Arbor quit while it was starting), it is already back: its other row is it, so leave this paused row as it is"

// conversationHolder is setupscan's look for this Arbor window (a seam: the
// unit tests' agents are not real processes); held is true when a process
// provably has the conversation.
var conversationHolder = func(userHome, arborHome, id, dir string) (string, bool) {
	return setupscan.ConversationHolder(setupscan.Real(userHome, arborHome), os.Getpid(), id, dir)
}

// ClaimRestore takes the conversation's restore claim in Arbor's home
// (workspace.LockRestore), shared by every Arbor window.
func (h treeHost) ClaimRestore(conversation string) (func(), error) {
	lock, err := h.m.ws.LockRestore(conversation)
	if errors.Is(err, workspace.ErrLocked) {
		return nil, agentops.ErrRestoringElsewhere
	}
	if err != nil {
		return nil, fmt.Errorf("its restore can't be claimed (%s)", common.CleanLine(err.Error(), 80))
	}
	return lock.Release, nil
}

// StartClaimed looks at the conversation's restore claim in Arbor's home
// without taking it (workspace.RestoreClaimed).
func (h treeHost) StartClaimed(key string) bool { return h.m.ws.RestoreClaimed(key) }

func (h treeHost) Tree() *tree.Manager  { return h.at().Tree() }
func (h treeHost) Book() *agentops.Book { return h.at().Book() }

// WaitsToBeRecorded and TrackIndex answer as the poll's (stores.go,
// tracking.go).
func (h treeHost) WaitsToBeRecorded(tmuxName string) bool {
	return h.m.agents.WaitsToBeRecorded(tmuxName)
}

// NameFree is the name table's answer (agentsview NameFree).
func (h treeHost) NameFree(name, project, node string) bool {
	return h.m.agents.NameFree(name, tracking.NameHolder{Project: project, Node: node})
}
func (h treeHost) TrackIndex() *tracking.Index { return h.m.trackIndex() }

// ProjectEngines is the poll's engine of every project whose tree can be used
// (stores.go).
func (h treeHost) ProjectEngines() []*agentops.State { return h.m.projectEngines() }

// HeldWhy says why a project is known to be held elsewhere (stores.go).
func (h treeHost) HeldWhy(id string) string { return h.m.heldWhyOf(id) }

// InProject runs fn with a project's lock held and its tree up to date, the
// engine of the keys working on that project meanwhile (stores.go keysIn).
func (h treeHost) InProject(id string, fn func()) string { return h.m.keysIn(id, fn) }
func (h treeHost) CursorNode() *tree.Node                { return h.at().CursorNode() }
func (h treeHost) SetCursor(id string)                   { h.at().SetCursor(id) }
func (h treeHost) Persist()                              { h.at().Persist() }

// ---- settings and providers ----

// SelectedProvider is the provider Arbor's own jobs use.
func (h treeHost) SelectedProvider() string { return h.m.keys.Settings.Provider }

func (h treeHost) EffectiveModel() string { return h.m.keys.EffectiveModel() }
func (h treeHost) SummaryModel() string {
	return h.m.keys.Settings.SmallModel(h.m.keys.Settings.Provider)
}
func (h treeHost) ProviderModel(id string) string  { return h.m.keys.Settings.Model(id) }
func (h treeHost) ProviderEffort(id string) string { return h.m.keys.Settings.Effort(id) }

// BackendNotReady says in a few words why a backend can't run a turn now, or
// returns "" when it can. A subscription CLI is ready when its program is
// there (and, for Codex, logged in).
func (h treeHost) BackendNotReady(id string) string {
	k := h.m.keys
	if id == programs.IDOpenCode {
		if !programs.ByID(id).OnPath(nil) {
			return "not installed"
		}
		return ""
	}
	if _, known := settingsview.ProviderByID(id); !known {
		return "not available"
	}
	if !k.CodexKnown {
		// Codex has not been checked yet. Ask for the check now (Update
		// starts it); this try is refused as "checking", the next one can
		// use the answer.
		k.CodexWanted = true
	}
	return k.NotReadyFor(id)
}

// ---- the Agents view's sessions ----

func (h treeHost) AgentsPolled() bool                        { return h.m.agents.Polled() }
func (h treeHost) ClaudeListUnknown() bool                   { return h.m.agents.ClaudeListUnread() }
func (h treeHost) AgentSessions() []claudecode.Session       { return h.m.agents.Sessions() }
func (h treeHost) SessionByID(id string) *claudecode.Session { return h.m.agents.SessionByID(id) }
func (h treeHost) ForgetMiss(id string)                      { h.at().ForgetMiss(id) }
func (h treeHost) AddMiss(id string) int                     { return h.at().AddMiss(id) }
func (h treeHost) MissesToRemove() int                       { return agentsview.MissesToRemove }

// ---- the project's agents as nodes ----
//
// The Agents view knows what an agent is doing and whether Arbor may type into
// it, so the Tree asks it (see agentops/agents.go). These are one-line
// answers; no answering logic lives here or in the Tree.

// ProjectAgents lists the agents of the project the engine works on, as the
// Agents view files them.
func (h treeHost) ProjectAgents() []agentops.AgentEntry { return h.at().ProjectAgents() }

// ---- what an agent fold opens with (agentops/sidechat.go) ----

// SideSource finds what a fold of an agent can open with.
func (h treeHost) SideSource(key string, maxTail int) agentops.SideSource {
	src := h.m.agents.SideSource(key, maxTail)
	return agentops.SideSource{Fork: src.Fork, Tail: src.Tail, Dir: src.Dir, Pane: src.Pane, Folder: src.Folder, ListedPane: src.ListedPane, Why: src.Why}
}

// AgentIdentity says which Codex agent is under a row key now.
func (h treeHost) AgentIdentity(key string, withThread bool) (string, string, bool) {
	return h.m.agents.AgentIdentity(key, withThread)
}

// SendToAgent types an agent fold's summary into an agent through the Agents
// view's answering path (the same code as r).
func (h treeHost) SendToAgent(key, prefix, text string) (tea.Cmd, bool) {
	return h.m.agents.SendToAgent(key, prefix, text)
}

// PanesInFolder lists the tmux panes working in dir (tmuxdesk.Desk.PanesIn).
func (h treeHost) PanesInFolder(ctx context.Context, dir, except string) ([]string, error) {
	return h.m.agents.PanesIn(ctx, dir, except)
}

// PutBackShown puts the agent in this pane back if it is shown beside Arbor
// (agentsview.State.PutBackPane).
func (h treeHost) PutBackShown(ctx context.Context, pane string) error {
	return h.m.agents.PutBackPane(ctx, pane)
}

// StopStartedAgent stops only the tmux agent Arbor started and recorded, after
// a fold's merge worked (agentsview, then tmuxdesk.Desk.StopStarted).
func (h treeHost) StopStartedAgent(ctx context.Context, session, pane string, pid int) (string, error) {
	out, err := h.m.agents.StopStarted(ctx, session, pane, pid)
	if err != nil {
		return "", err
	}
	switch out {
	case tmuxdesk.Stopped:
		return agentops.WasStopped, nil
	case tmuxdesk.NameTaken:
		return "had already ended (another agent now has its tmux name and was left alone)", nil
	case tmuxdesk.AlreadyGone:
	}
	return "had already ended", nil
}

func (h treeHost) QuitBlocked(ctx context.Context, session, pane string, pid int, q programs.Quit) string {
	return h.m.agents.QuitBlocked(ctx, session, pane, pid, q)
}

func (h treeHost) ShownSession(ctx context.Context, n *tree.Node, dir string, taken, past []string) (id, why string) {
	return h.m.agents.ShownSession(ctx, agentsview.ShownAsk{Runtime: n.AgentRuntime, Pane: n.Process.TmuxPane, PID: n.Process.TmuxPID, Dir: dir, Own: n.ResumeID,
		Since: tracking.ParseStart(n.Process.PaneStart), Taken: taken, Past: past})
}

func (h treeHost) QuitStartedAgent(ctx context.Context, session, pane string, pid int, q programs.Quit) (string, agentops.QuitTry, error) {
	out, t, err := h.m.agents.QuitStarted(ctx, session, pane, pid, q)
	try := agentops.QuitTry{Entered: t.Entered, Quit: t.Quit, Why: t.Why}
	if err != nil {
		return "", try, err
	}
	switch {
	case try.Quit:
		return "quit with its own " + q.Typed, try, nil
	case out == tmuxdesk.Stopped:
		return agentops.WasStopped, try, nil
	case out == tmuxdesk.NameTaken:
		return "had already ended (another agent now has its tmux name and was left alone)", try, nil
	}
	return "had already ended", try, nil
}

var _ agentops.StartedQuitter = treeHost{}

func (h treeHost) BackgroundOnly(n *tree.Node) string { return h.m.agents.BackgroundOnly(n) }

var _ agentops.BackgroundKnower = treeHost{}

func (h treeHost) FindAgent(ctx context.Context, session, pane, runtime string) (tmuxdesk.FoundAgent, string, error) {
	return h.m.agents.FindAgent(ctx, session, pane, programs.ByRuntime(runtime))
}

func (h treeHost) EndFoundAgent(ctx context.Context, session, pane, runtime string, found tmuxdesk.FoundAgent) (agentops.QuitTry, error) {
	t, err := h.m.agents.EndFound(ctx, session, pane, found, programs.ByRuntime(runtime))
	return agentops.QuitTry{Entered: t.Entered, Quit: t.Quit, Why: t.Why}, err
}

var _ agentops.AgentFinder = treeHost{}

// StartNote is agentsview.State.StartNote.
func (h treeHost) StartNote(session string) string { return h.m.agents.StartNote(session) }

// ResumeAgent starts a paused agent again, continuing its own session
// (agentsview.State.ResumeAgent).
func (h treeHost) ResumeAgent(ctx context.Context, runtime, id, dir, name string, skip bool) (string, string, int, error) {
	st, err := h.m.agents.ResumeAgent(ctx, runtime, id, dir, name, skip)
	return st.Name, st.Pane, st.PID, err
}

// ResumePaused is w on a paused agent (agentsview.State.ResumePaused).
func (h treeHost) ResumePaused(ctx context.Context, runtime, id, dir, name string, skip bool) (string, string, int, bool, error) {
	st, fresh, err := h.m.agents.ResumePaused(ctx, runtime, id, dir, name, skip)
	return st.Name, st.Pane, st.PID, fresh, err
}

// ---- restoring agents a restart stopped (agentops/restore.go) ----

// TrackedNode is the record of the keys' project a listed session is bound
// to by the tracking rule (tracking.go).
func (h treeHost) TrackedNode(id string) *tree.Node { return h.at().TrackedNode(id) }

// Identifier reads a just-started process's identity (agentsview).
func (h treeHost) Identifier() func(ctx context.Context, pid int) (string, string) {
	return h.m.agents.Identifier()
}

var (
	_ agentops.StartedGoneReader = treeHost{}
	_ agentops.StartedGoneReader = storeHost{}
)

func (h treeHost) StartedGone() func(pid int) bool { return h.m.agents.StartedGone() }

// ProcessGone reads the last poll's check of a recorded agent process.
func (h treeHost) ProcessGone(pid int, start string) (bool, bool) {
	return h.m.agents.ProcessGone(pid, start)
}

func (h treeHost) ProcessReader() func(pids []int) (map[int]string, map[int]bool) {
	return h.m.agents.ProcessReader()
}

func (h treeHost) PaneReader() func(ctx context.Context) ([]agentops.TmuxPane, error) {
	read := h.m.agents.PaneOwnersReader()
	return func(ctx context.Context) ([]agentops.TmuxPane, error) {
		owners, err := read(ctx)
		if err != nil {
			return nil, err
		}
		panes := make([]agentops.TmuxPane, 0, len(owners))
		for pid, o := range owners {
			panes = append(panes, agentops.TmuxPane{Session: o.Session, Pane: o.PaneID, PID: pid})
		}
		return panes, nil
	}
}

// RestartedProcessOf finds the live process a stale record's agent runs as
// now (agentsview.State.RestartedProcessOf).
func (h treeHost) RestartedProcessOf(n *tree.Node) (agentops.LiveProcess, bool) {
	return h.at().RestartedProcessOf(n)
}

// TmuxServer is the tmux server the last poll saw.
func (h treeHost) TmuxServer() (string, bool) { return h.m.agents.TmuxServer() }

// RestoreRefusal says why no restore can start now.
func (h treeHost) RestoreRefusal() string { return h.m.agents.RestoreRefusal() }

// RestoreAgent restores one agent (agentsview.State.RestoreAgent).
func (h treeHost) RestoreAgent(ctx context.Context, spec agentops.RestoreSpec) (agentops.RestoreResult, error) {
	res, err := h.m.agents.RestoreAgent(ctx, agentsview.RestoreSpec(spec))
	return agentops.RestoreResult{Pane: tracking.Pane{Session: res.Name, ID: res.Pane, First: tracking.Proc{PID: res.PID}}, Reused: res.Reused, Running: res.Running, Fresh: res.Fresh, NewID: res.NewID}, err
}

// NoteRestarted tells the Agents view a restored agent was started.
func (h treeHost) NoteRestarted(spec agentops.RestoreSpec, res agentops.RestoreResult) {
	h.m.agents.NoteRestarted(agentsview.RestoreSpec(spec), agentsview.Restored{Name: res.Pane.Session, Pane: res.Pane.ID, PID: res.Pane.First.PID, Reused: res.Reused, Fresh: res.Fresh, NewID: res.NewID})
}

// LaunchOf reads how a Claude process was launched.
func (h treeHost) LaunchOf(pid int, start string) (agentops.RestartLaunch, string) {
	l, why := h.m.agents.LaunchOf(pid, start)
	return agentops.RestartLaunch(l), why
}

var (
	_ agentops.ModeKeeper = treeHost{}
	_ agentops.ModeReader = treeHost{}
	_ agentops.ModeTimer  = treeHost{}

	_ agentops.IdentityReader = treeHost{}
)

func (h treeHost) IdentityGone(role string, k programs.Kind) bool { return h.m.identityGone(role, k) }

func (h treeHost) IdentityMode(role string) string { return h.m.identityMode(role) }

func (m *Model) identityMode(role string) string {
	roles, _, err := m.ws.LoadRoles()
	if err != nil {
		return ""
	}
	r, _ := m.roleNamed(roles, role)
	return r.Permission
}

func (m *Model) roleNamed(roles []workspace.Role, name string) (workspace.Role, bool) {
	if role, ok := workspace.FindRole(roles, name); ok {
		return role, true
	}
	return m.ws.FindFormerRole(name)
}

func (m *Model) identityGone(role string, k programs.Kind) bool {
	_, problem := m.checkAgentStartOn(role, k.ID)
	return problem != ""
}

func (h treeHost) ModeAgain(id, dir string, skip bool, permission string) (bool, string) {
	return agentsview.ModeFlags(h.m.agents.RecordedMode(id, dir), skip, permission)
}

func (h treeHost) ModeAt(id, dir string) time.Time { return h.m.agents.RecordedModeAt(id, dir) }

func (h treeHost) WithoutStraySkip(l agentops.RestartLaunch) agentops.RestartLaunch {
	return agentops.RestartLaunch(h.m.agents.WithoutStraySkip(agentsview.RestartLaunch(l)))
}

// BackgroundCommands lists the commands left running under a Claude process.
func (h treeHost) BackgroundCommands(pid int) ([]string, string) {
	return h.m.agents.BackgroundCommands(pid)
}

// ResumeKeeping starts an adopted agent again with its old flags and name.
func (h treeHost) ResumeKeeping(ctx context.Context, id, dir, name string, l agentops.RestartLaunch) (string, string, int, error) {
	st, err := h.m.agents.ResumeKeeping(ctx, id, dir, name, agentsview.RestartLaunch(l))
	return st.Name, st.Pane, st.PID, err
}

// OwnTmuxSession is the tmux session Arbor runs in.
func (h treeHost) OwnTmuxSession() string { return h.m.agents.OwnTmuxSession() }

// RestartRows lists every agent of every project for :restart.
func (h treeHost) RestartRows() []agentops.RestartRow {
	var out []agentops.RestartRow
	for _, r := range h.m.agents.RestartRows() {
		out = append(out, agentops.RestartRow(r))
	}
	return out
}

// SendResult reads the Agents view's reply result for a fold's send.
func (h treeHost) SendResult(msg tea.Msg) (bool, error) {
	if done, ok := msg.(agentsview.ReplyDoneMsg); ok {
		return true, done.Err
	}
	return false, nil
}

// EditText opens text in the editor and hands back what was saved. The scratch
// file lives in Arbor's own home folder and is removed afterwards.
func (h treeHost) EditText(text string, done func(string, error) tea.Msg) tea.Cmd {
	dir := filepath.Join(h.m.ws.Home(), "tmp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		h.m.notice = "Could not make a file to edit: " + err.Error()
		return nil
	}
	f, err := os.CreateTemp(dir, "summary-*.txt")
	if err != nil {
		h.m.notice = "Could not make a file to edit: " + err.Error()
		return nil
	}
	path := f.Name()
	_, werr := f.WriteString(text + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(path)
		h.m.notice = "Could not write the file to edit: " + werr.Error()
		return nil
	}
	cmd := common.EditorCommand(h.m.editorSetting(), path)
	return ui.ExecProcess(cmd, func(err error) tea.Msg {
		data, rerr := os.ReadFile(path)
		os.Remove(path)
		if err == nil {
			err = rerr
		}
		return done(string(data), err)
	})
}

// ReviewTarget is the folder and branch of the review that is running or whose
// findings are on screen; ok is false while there is none (or only its picker).
func (h treeHost) ReviewTarget() (dir, branch string, running, ok bool) {
	r := h.m.review
	if r == nil || r.Phase == review.Picking {
		return "", "", false, false
	}
	return r.Target.Dir, r.Target.Branch, r.Phase == review.Running, true
}

// ---- views.go ----

// treeRightPane draws the right pane of an agent fold, ship, pause or branch
// question (the fold pane, or the branch question's header).
func (m *Model) treeRightPane(width, height int) string {
	// While the branch question is open, the pane says in full what Enter will
	// do (agentsview.Prompt.Header), because the status bar line is too short.
	if p := m.agents.Prompt(); m.agents.PromptOpen() && p.Header != "" {
		return m.promptHeaderPane(p.Header, width, height)
	}
	out := ""
	m.keysLook(m.tv.FlowProject(), func() { out = m.tv.RightPane(width, height) }) // drawn from its own project
	return out
}

// promptHeaderPane draws a question's header. It scrolls with Shift+Up and
// Shift+Down when it is longer than the pane.
func (m *Model) promptHeaderPane(header string, width, height int) string {
	if m.headerFor != header { // a new question starts at the top
		m.headerFor, m.headerScroll = header, 0
	}
	out, maxOffset := ui.WrapPaneAt(header, width, height, m.headerScroll)
	m.headerMax, m.headerScroll = maxOffset, min(m.headerScroll, maxOffset)
	return out
}

// scrollPromptHeader scrolls the header of the open question; it reports
// whether one is showing.
func (m *Model) scrollPromptHeader(lines int) bool {
	if p := m.agents.Prompt(); !m.agents.PromptOpen() || p.Header == "" {
		return false
	}
	m.headerScroll = min(max(m.headerScroll+lines, 0), m.headerMax)
	return true
}

// ---- update_nav.go ----

// treeScroll scrolls the right pane of a fold, ship or pause (treeRightPane).
func (m *Model) treeScroll(lines int) {
	if m.agents.DiffScroll(lines) { // the diff pane (D) scrolls itself
		return
	}
	if m.scrollPromptHeader(lines) { // a long header in the branch question
		return
	}
	m.tv.ScrollPane(lines) // the fold and ship panes scroll too
}

// OutsideForkRefusal and OutsideStop are the checks and the polite stop of an
// agent Arbor did not start (agentsview/agents_outside.go).
func (h treeHost) OutsideForkRefusal(n *tree.Node) string { return h.m.agents.OutsideForkRefusal(n) }

// AgentDeleted is d taking an agent off the list (agentsview/agents_delete.go).
func (h treeHost) AgentDeleted(project, nodeID, key, sessionID string) {
	h.m.agents.RowDeleted(project, nodeID, key, sessionID)
}
func (h treeHost) OutsideStopRefusal(n *tree.Node) string { return h.m.agents.OutsideStopRefusal(n) }
func (h treeHost) OutsideStop(ctx context.Context, pid int, start string) error {
	return h.m.agents.OutsideStop(ctx, pid, start)
}

// visibleNodes is the Tree's rows: every node the tree pane draws. The cursor,
// its moves and the vim motions all go through this.
func (m *Model) visibleNodes() []*tree.Node {
	return ui.VisibleNodesFrom(m.tree, "")
}
