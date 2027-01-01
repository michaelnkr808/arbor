package app

import (
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/hooks"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is where the shell and the Agents view (internal/agentsview) meet:
// the Host the view asks things of, the routing and
// life-cycle functions, the motions and the entry cases. Nothing else in
// internal/app names the view's internals.

// agentsFields is everything the Agents view keeps in the Model (embedded
// there): the view's own State, and the one thing the shell holds for the
// review plumbing (see the marked block at the end of this file).
type agentsFields struct {
	agents agentsview.State
	// lastAgentEdit is the editor command most recently handed to Bubbletea
	// for a new agent's prompt, so tests can look at it without running an
	// editor.
	lastAgentEdit *exec.Cmd
}

// agentsNew runs in New: give the view its Host and register the listeners.
func (m *Model) agentsNew() { m.agents.Start(agentsHost{m}) }

// agentsStart is the Agents group's part of Init: the first poll of Claude
// Code's session list (nil when claude is off).
func (m *Model) agentsStart() tea.Cmd {
	m.agents.RecoverLive() // put back a pane a crashed Arbor left beside it (live.go)
	return m.agents.StartPolling()
}

// agentsAfterUpdate is what the Agents group adds to the end of every Update:
// the notifications and history records that were queued.
func (m *Model) agentsAfterUpdate() tea.Cmd {
	return tea.Batch(m.agents.AfterUpdate(), m.remoteNotifyCmd())
}

// agentsAfterPoll runs after every message: when it was a poll result, take in
// the usage figures the agents saved (one tiny file), so the border figure
// follows them without :usage being opened. Never in the draw.
func (m *Model) agentsAfterPoll(msg tea.Msg) {
	if _, ok := msg.(agentsview.ClaudePollMsg); ok {
		m.mergeSavedUsage()
	}
}

// agentsAfterKey is what the Agents group adds after every key press: the key
// may have moved to another Claude session, so read its output and screen.
func (m *Model) agentsAfterKey() tea.Cmd {
	m.pipelineLook()
	return m.agents.AfterKey()
}

// agentsQuit ends the polling loop (the Claude sessions keep running).
// A pane shown beside Arbor goes back first, so quitting never leaves one.
func (m *Model) agentsQuit() {
	m.agents.PutBackLive()
	m.agents.StopClaude()
}

// EnableClaude, EnableDesk, EnableNotify and StopClaude are how main turns the
// view's outside programs on and off.
func (m *Model) EnableClaude(c *claudecode.Client) { m.agents.EnableClaude(c) }
func (m *Model) EnableDesk(d *tmuxdesk.Desk)       { m.agents.EnableDesk(d) }

// EnableHooks turns on the person's event hooks (hooks.json); without it no
// hook ever runs. HookLastWords is each hook's last result, for Settings.
func (m *Model) EnableHooks(r *hooks.Runner)      { m.agents.EnableHooks(r) }
func (m *Model) HookLastWords() map[string]string { return m.agents.HookLastWords() }
func (m *Model) StopClaude() {
	m.agents.PutBackLive() // also on the ways out that skip quit (a hangup)
	m.agents.StopClaude()
}

// ---- views.go ----

// agentsKey gives a key to the Agents view. The bool is true when it used it.
func (m *Model) agentsKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	// the cursor, < > and the Tree's b B u P w come first
	// (onescreen_keys.go), except while the Agents view is waiting for the next
	// key of a question it asked (the digit after A, the letter
	// after z): that key belongs to the question, and any key but the answer
	// means never mind.
	if m.inboxShowing() { // the inbox has the left side (inbox.go)
		if m.agents.AnswerModeOn() || m.agents.AnswerWaiting() || m.agents.FoldPrefixPending() {
			return m.agents.HandleKey(msg) // the digit after A: the list's own question
		}
		return m.inboxKey(msg)
	}
	if m.oneShowing() && !m.agents.AnswerModeOn() && !m.agents.AnswerWaiting() && !m.agents.FoldPrefixPending() {
		if cmd, used := m.oneScreenKey(msg); used {
			return cmd, true
		}
	}
	return m.agents.HandleKey(msg)
}

// ---- motions.go ----

// agentsSideMotion is za, zo and zc: they fold the project the cursor is in.
func (m *Model) agentsSideMotion(mo motion) {
	if m.inboxShowing() {
		return // the inbox has no folds
	}
	switch mo.kind {
	case motionOpenFold:
		m.agents.Fold("o")
	case motionCloseFold:
		m.agents.Fold("c")
	case motionToggleFold:
		m.agents.Fold("a")
	default:
		// the Agents view has no other fold motion
	}
}

// agentsSuspendsVim reports whether the Agents view is asking a question that
// needs every key. It asks none now (d's question is the Tree's).
func (m *Model) agentsSuspendsVim() bool { return false }

// ---- update_nav.go ----

// agentsPickerKey gives a key to the c picker while it is open. The bool is
// false when it is not open.
func (m *Model) agentsPickerKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	if m.agents.FilingOpen() { // the m list: file an agent under a project
		return m, m.agents.FilingKey(msg), true
	}
	if !m.agents.PickerOpen() {
		return m, nil, false
	}
	return m, m.agents.HandlePickerKey(msg), true
}

// agentsPromptKey gives a key to the prompt that starts a Claude Code session
// while it is open. The bool is false when it is not open.
func (m *Model) agentsPromptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	if m.agents.ProjectReplyOpen() {
		return m, m.agents.ProjectReplyKey(msg), true
	}
	if m.agents.ReplyOpen() { // the reply box (r) takes every key
		cmd, _ := m.agents.HandleKey(msg)
		return m, cmd, true
	}
	if m.agents.NotesTakeKeys() { // a diff Tab gave the keys to (notes on its lines, agentsview/diff_notes.go) takes every key
		cmd, _ := m.agents.HandleKey(msg)
		return m, cmd, true
	}
	if m.oneShowing() { // the questions of the agent actions: restore, stop or delete, and a fold, ship or pause pane
		if m.tv.RestorePending() { // R's "Restore N agents? y/n": y ends the bottom line's count for this run; any other answer keeps it while restart rows remain
			cmd := m.tv.RestoreKey(msg)
			if msg.String() == "y" {
				m.agents.HideRestoreNote()
			}
			return m, cmd, true
		}
		if m.tv.StopPending() { // answered in the project of the agent it is about
			return m, m.keysAnswer(msg, func() tea.Cmd { return m.tv.StopKey(msg) }), true
		}
		if m.tv.ConfirmOpen() { // an agent fold's summary: y, n, e or Esc
			return m, m.keysAnswer(msg, func() tea.Cmd { return m.tv.ConfirmKey(msg) }), true
		}
	}
	if !m.claudePromptOpen() {
		return m, nil, false
	}
	model, cmd := m.handleClaudePromptKey(msg)
	return model, cmd, true
}

func (m *Model) answerWaitLost() string {
	inbox := m.agents.AnswerWaitTag() == answerWaitInbox
	switch {
	case !m.oneShowing() || m.inboxShowing() != inbox:
		return "the view changed"
	case !m.oneLabelsReach():
		return "something opened over it"
	case !m.highlightIs(m.agents.AnswerWaitKey()) && inbox:
		return "the highlighted agent in the inbox changed"
	case !m.highlightIs(m.agents.AnswerWaitKey()):
		return "the cursor moved to another agent"
	}
	return ""
}

func (m *Model) endAnswerModeIfMoved() bool {
	if !m.agents.AnswerModeOn() {
		return false
	}
	key, tag := m.agents.AnswerModeFor()
	if m.inboxShowing() == (tag == answerWaitInbox) && m.highlightIs(key) {
		return false
	}
	m.agents.CloseAnswerModeMoved()
	m.gate.closed, m.gate.closedDrawn = true, false
	return true
}

func isDigitKey(k tea.KeyMsg) bool {
	s := k.String()
	return len(s) == 1 && s[0] >= '1' && s[0] <= '9'
}

func (m *Model) highlightIs(rowKey string) bool {
	row, ok := m.agents.CursorRow()
	if !ok || row.Key != rowKey {
		return false
	}
	if !m.inboxShowing() {
		return true
	}
	it, ok := m.inbox.Selected(m.inboxItems())
	return ok && it.RowKey == rowKey
}

const answerWaitInbox = "inbox"

// agentsScroll is the wheel over the Agents view's right pane: the diff pane
// scrolls itself.
func (m *Model) agentsScroll(lines int) {
	m.agents.DiffScroll(lines)
}

// ---- model.go ----

// agentsUpdate handles the messages that belong to the Agents view and the
// Claude Code sessions. The bool is false for any other message.
func (m *Model) agentsUpdate(msg tea.Msg) (tea.Cmd, bool) {
	if _, read := msg.(agentsview.PreviewMsg); read && m.agents.AnswerWaiting() {
		if why := m.answerWaitLost(); why != "" {
			name := m.agents.AnswerWaitShown()
			m.agents.CancelAnswerWait()
			m.notice = "Stopped waiting for " + name + "'s screen: " + why + " (A to look again)"
		}
	}
	switch msg.(type) {
	case agentsview.ProjectReplyScanMsg, agentsview.ProjectReplyStepMsg:
		return m.agents.HandleProjectReply(msg), true
	}
	switch msg.(type) {
	case agentsview.ClaudeTickMsg, agentsview.ClaudePollMsg:
		m.takeSettings()
		m.takeMachines()
	}
	if _, isPoll := msg.(agentsview.ClaudePollMsg); isPoll {
		m.pipe.look = m.one.overlay == ovPipeline
		m.pipelineLook()
	}
	cmd, ok := m.agents.Update(msg)
	if _, isPoll := msg.(agentsview.ClaudePollMsg); isPoll {
		m.pollAnswered = true
		m.switcher.followOrder()
	}
	if _, marked := msg.(agentsview.SpecialistMarkedMsg); marked {
		cmd = tea.Batch(cmd, m.inboxRequestsCmd()) // the answered request leaves the inbox now (inbox_requests.go)
	}
	if poll, isPoll := msg.(agentsview.ClaudePollMsg); isPoll && poll.Err == nil && !m.hold.elsewhere {
		// (While the project is held elsewhere none of this follow-up work
		// starts: it may change agents or the tree. The next poll does it.)
		// After a successful poll, look (off the UI thread) at whether a parent
		// merged a child it was asked to merge (foldfinish.go), at most every few
		// minutes the automatic tmux sweep (sweep.go), and one round of the
		// autopilot (autopilot.go).
		cmd = tea.Batch(cmd, m.checkFoldMerges(), m.sweepTick(), m.autopilotTick(), m.inboxTick(false))
		// The leads' stale-brief nudge (leadkeep.go) and a :close's waits (close.go).
		cmd = tea.Batch(cmd, m.leadKeepTick(), m.closePollTick(), m.outsideTick())
		cmd = tea.Batch(cmd, m.setupMovesTick())                 // arbor setup's pending moves (setupmoves.go)
		m.inboxAfterPoll()                                       // who started needing you, for the inbox's order (inbox.go)
		if said := m.ws.TakeCloseClaimNotices(); len(said) > 0 { // a damaged claims file moved aside (close.go)
			m.notice = strings.Join(said, "; ")
		}
		// The specialists' last-active stamps, for the retirement flags (inbox_requests.go).
		cmd = tea.Batch(cmd, m.inboxStampActivity())
	} else if isPoll && !m.hold.elsewhere {
		cmd = tea.Batch(cmd, m.closeAfterFailedList())
	}
	return cmd, ok
}

// agentsInputCmd gives the prompt that starts a Claude Code session the text
// input's own traffic (its cursor blink) while it is open; nil otherwise.
func (m *Model) agentsInputCmd(msg tea.Msg) tea.Cmd {
	if m.agents.ProjectReplyOpen() {
		return m.agents.UpdateProjectReplyInput(msg)
	}
	if m.agents.ReplyOpen() {
		return m.agents.UpdateReplyInput(msg)
	}
	if m.agents.NoteBoxOpen() {
		return m.agents.UpdateNoteInput(msg)
	}
	if !m.claudePromptOpen() {
		return nil
	}
	var cmd tea.Cmd
	p := m.agents.Prompt()
	p.Input, cmd = p.Input.Update(msg)
	return cmd
}

// agentsOverlay draws the c picker (or the m list) over the whole window while it is open.
// The bool is false when it is not open.
func (m *Model) agentsOverlay() (string, bool) {
	if m.agents.FilingOpen() {
		return ui.RenderAgentPicker(m.agents.FilingView(), m.width, m.height), true
	}
	if m.agents.PickerOpen() {
		return ui.RenderAgentPicker(m.agents.PickerView(), m.width, m.height), true
	}
	if m.nameQuestionOpen() {
		return ui.RenderNamePrompt(m.nameQuestionView(), m.width, m.height), true
	}
	return "", false
}

// agentsPromptView is the status bar's prompt while a Claude Code session is
// being started, or "".
func (m *Model) agentsPromptView() string { return m.claudePromptView() }

// agentsMotions is the Agents view's selectable rows (headings are skipped).
func (m *Model) agentsMotions() motionList {
	if m.inboxShowing() { // the inbox's items (inbox.go)
		return m.inboxMotions()
	}
	if m.oneShowing() { // the display order of the one screen (onescreen.go)
		return m.oneMotions()
	}
	rows := m.agents.SelectableRows()
	return motionList{
		size:   rows.Size,
		cursor: rows.Cursor,
		jump:   rows.Jump,
		step:   m.stepRepeatedly(m.agents.MoveCursor),
		label:  rows.Label,
		page:   m.halfPage(),
	}
}

// ---- the Host: what the Agents view asks of the shell ----

// agentsHost is the Model as the Agents view sees it (agentsview.Host).
type agentsHost struct{ m *Model }

// DiffIsPanel reports whether the panel shows the agent's diff itself, with
// nothing of the shell over it: only then does Tab give the diff the keys
// (agentsview/diff_notes.go).
func (h agentsHost) DiffIsPanel() bool { return strings.HasPrefix(h.m.onePanelTitle(), "diff") }

func (h agentsHost) Notice() string { return h.m.notice }
func (h agentsHost) SetNotice(text string) {
	if n := h.m.leadUndriven; n != "" {
		h.m.leadUndriven = ""
		if strings.HasPrefix(text, common.CleanLine(n, 30)+" is now the lead of ") {
			text += leadUndrivenNote
		}
	}
	h.m.notice = text
}
func (h agentsHost) Workspace() *workspace.Workspace { return h.m.ws }
func (h agentsHost) Project() workspace.Project      { return h.m.project }
func (h agentsHost) ProjectName() string             { return h.m.projectName() }
func (h agentsHost) UserHome() string                { return h.m.userHome }
func (h agentsHost) View() common.ViewKind           { return h.m.view }
func (h agentsHost) LogEvent(text string) error      { return h.m.logEvent(text) }

// LogEventIn files a line under a project's name (stores.go nameOfProject).
func (h agentsHost) LogEventIn(projectID, text string) error {
	return h.m.logEventIn(h.m.nameOfProject(projectID), text)
}
func (h agentsHost) ShowView(v common.ViewKind) { h.m.showView(v) }

func (h agentsHost) PollSetting() (time.Duration, bool) {
	return h.m.keys.settings.PollEvery(), true
}

// TeamSetting is the "Team file" setting.
func (h agentsHost) TeamSetting() bool { return h.m.keys.settings.TeamFile() }

// SummaryProvider is the small model the summaries use, for the team file's
// lines (teamSummaryProvider, so a test never reaches a real model).
func (h agentsHost) SummaryProvider() (llm.Provider, error) { return teamSummaryProvider(h.m) }

// teamSummaryProvider builds the summary model's provider: the "Summary
// model" setting (haiku by default; "off" keeps the user's own model), as the
// fold, finish and ship summaries do. Tests replace it.
var teamSummaryProvider = func(m *Model) (llm.Provider, error) {
	return m.tv.ProviderFor(treeHost{m}.SummaryModel())
}

func (h agentsHost) QuietSetting() (time.Duration, bool) {
	return h.m.keys.settings.QuietAfter(), true
}

// AgentModelSetting is the Agent model setting (sonnet unless changed); ""
// means pass no --model.
func (h agentsHost) AgentModelSetting() string { return h.m.keys.settings.NewAgentModel() }

// AgentEffortSetting is the "New agent effort" setting: the --effort level a
// new Claude agent starts with, "" for no flag. The c picker reads it through
// its small effortSettingHost interface.
func (h agentsHost) AgentEffortSetting() string { return h.m.keys.settings.NewAgentEffort() }

// DefaultSkipSetting is true only for the deliberate default_permissions=skip
// setting.
func (h agentsHost) DefaultSkipSetting() bool { return h.m.keys.settings.SkipByDefault() }

func (h agentsHost) Tree() *tree.Manager                { return h.m.tree }
func (h agentsHost) ClaudeNodeFor(id string) *tree.Node { return h.m.claudeNodeFor(id) }
func (h agentsHost) Persist()                           { h.m.persist() }

// SyncNodes is the poll's node sync of every listed project (stores.go). A
// project held elsewhere (projectlock.go) is skipped: the next poll that has
// its lock does it.
func (h agentsHost) SyncNodes(polledAt time.Time) { h.m.syncAll(polledAt) }

// ProjectTrees is every listed project's tree Arbor holds, the open one's
// first (stores.go).
func (h agentsHost) ProjectTrees() []agentsview.ProjectTree { return h.m.projectTrees() }

// ClaudeNodeIn is the live Claude node of a session id in a project's tree.
func (h agentsHost) ClaudeNodeIn(projectID, id string) *tree.Node {
	return h.m.claudeNodeIn(projectID, id)
}

// InProject runs fn on a project's tree with its lock held and the tree up to
// date; persist saves it under that lock (stores.go inProject).
func (h agentsHost) InProject(projectID string, fn func(t *tree.Manager, persist func())) string {
	return h.m.inProject(projectID, func(s *projectStore) {
		fn(s.tree, storeHost{treeHost{h.m}, s}.Persist)
	})
}

func (h agentsHost) SessionToCopy(projectID string, n *tree.Node, was string) (id, why string, still func() string) {
	s := h.m.storeOf(projectID)
	switch {
	case s == nil:
		return "", "Arbor doesn't list that project any more", nil
	case s.bad != nil:
		return "", badWhy(s), nil
	}
	return s.engine.SessionToCopy(n, was)
}

func (h agentsHost) OpenClaudePrompt(stage agentsview.PromptStage, initial string) tea.Cmd {
	return h.m.openClaudePrompt(stage, initial)
}

func (h agentsHost) CloseClaudePrompt() { h.m.closeClaudePrompt() }

// EditFile hands the terminal to the editor setting (or $EDITOR) on a file;
// ui.ExecProcess pauses Arbor while it runs.
func (h agentsHost) EditFile(path string, done func(error) tea.Msg) tea.Cmd {
	cmd := common.EditorCommand(h.m.editorSetting(), path)
	h.m.lastAgentEdit = cmd
	return ui.ExecProcess(cmd, func(err error) tea.Msg { return done(err) })
}

func (h agentsHost) StartTimeout() time.Duration { return startTimeout }

func (h agentsHost) StartFailure(what string, err error) string {
	return startFailureFor(what, err)
}

func (h agentsHost) CheckAgentStart(role string) (tmuxdesk.StartOptions, string) {
	return h.m.checkAgentStart(role)
}

func (h agentsHost) ResolveAgentStart(role string) (tmuxdesk.StartOptions, string) {
	return h.m.resolveAgentStart(role)
}

func (h agentsHost) CheckAgentStartOn(role, program string) (tmuxdesk.StartOptions, string) {
	return h.m.checkAgentStartOn(role, program)
}

func (h agentsHost) ResolveAgentStartOn(role, program string) (tmuxdesk.StartOptions, string) {
	return h.m.resolveAgentStartOn(role, program)
}

// OverlayMotion is the c picker's list in the vim motions, shared with the
// other full-screen lists.
func (h agentsHost) OverlayMotion(msg tea.KeyMsg, labels []string, cursor *int, enter func() tea.Cmd) (tea.Cmd, bool) {
	l := flatList(len(labels), cursor, func(i int) string { return labels[i] }, h.m.overlayHalfPage())
	l.enter = enter
	return h.m.overlayMotion(msg, l)
}

func (h agentsHost) AddProject(dir string) bool { return h.m.addProjectNotice(dir).ok }

// ---- the review plumbing (the review group edits only this block) ----
//
// The Agents view starts reviews (R) and the history
// keeps a line about the last one. The review state is the shell's (host_review.go,
// package internal/review); these are the functions that connect the two with
// plain values.

func (h agentsHost) BeginReview() tea.Cmd { return h.m.beginReview() }

func (h agentsHost) IsLinkedWorktree(dir string) bool { return review.IsLinkedWorktree(dir) }

// ReviewVerdict is the review on screen, when it finished with a result.
func (h agentsHost) ReviewVerdict() (agentsview.ReviewVerdict, bool) {
	rv := h.m.review
	if rv == nil || rv.Phase != review.Shown || rv.Problem != "" || rv.Empty {
		return agentsview.ReviewVerdict{}, false
	}
	return agentsview.ReviewVerdict{Token: rv, Dir: rv.Target.Dir, Branch: rv.Target.Branch, Role: rv.Role.Name, Findings: rv.Findings}, true
}

// ---- end of the review plumbing ----

// ---- shims for shell files that have not moved yet ----
//
// update_nav.go, approve.go, settings_notify.go, motions.go and
// host_tree.go still call these old names. Each is one line into the view; the
// group that moves the file calls the view directly and deletes the shim.

// leadPromptVariable is the environment variable that marks an agent started
// with a prompt file.
const leadPromptVariable = agentsview.LeadPromptVariable

func (m *Model) agentPickerOpen() bool { return m.agents.PickerOpen() || m.agents.FilingOpen() }
func (m *Model) reloadNotifyConfig()   { m.agents.ReloadNotifyConfig() }

// abs is the absolute value of an int (motions.go and home.go use it).
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
