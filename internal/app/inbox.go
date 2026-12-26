package app

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/notify"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file wires the inbox (internal/inboxview), Arbor's second main view,
// into the one screen.
//
// The idea in plain words: Tab swaps the list on the left for the
// inbox, everything that waits on the owner across every project; Tab again
// swaps back. The right side does not change: the agent shown beside Arbor
// stays. Acting on an item never has a code path of its own: for an agent the
// inbox puts the Agents cursor on that agent's row (as W does) and hands the
// key to the list's own handler, so Enter, r and A run exactly as they do on
// the list, with the same checks. The pull requests and the flags are read in
// commands, never on the UI thread; the only thing the inbox writes is the
// dismiss file (x), through internal/workspace.

// inboxFields is the inbox's part of the Model (embedded there).
type inboxFields struct {
	inbox inboxview.State
	// inboxPoller reads the pull requests; nil is inboxDefaultPoller.
	inboxPoller *inboxview.Poller
	// inboxOpener opens an address in the browser; nil is openInBrowser.
	inboxOpener func(ctx context.Context, url string) error
	// inboxLive runs the background reads even where inboxAuto is off (tests).
	inboxLive    bool
	pollAnswered bool
	// inboxLoaded is true once the dismiss file has been read.
	inboxLoaded bool
	// reqPanel is the request the details panel shows (inbox_requests.go),
	// and inboxActivity the specialists' last-active stamps.
	reqPanel      requestPanel
	inboxActivity activityState
	// inboxSeenHash is, per request, the hash its details panel was opened at.
	inboxSeenHash  map[string]string
	inboxAutoTried map[string]bool
	remoteNotifier *notify.Notifier
	remoteWatch    *notify.RemoteWatch
	remoteCfg      workspace.NotifyConfig
	remoteStatuses func() []machines.Status
}

// inboxAuto turns the background reads on (every agents poll asks whether a
// read is due). Tests turn it off in TestMain, so no test reads in the
// background unless it asks to (inboxLive).
var inboxAuto = true

// inboxDefaultPoller is the real pull request read (gh on PATH). TestMain
// replaces it with one that finds no gh, so no test ever reaches GitHub.
var inboxDefaultPoller = inboxview.Poller{}

// openInBrowser opens a pull request's address with open (macOS) or
// xdg-open, no shell, the address as the one argument. TestMain replaces it.
var openInBrowser = func(ctx context.Context, url string) error {
	bin := "xdg-open"
	if runtime.GOOS == "darwin" {
		bin = "open"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return errors.New(bin + " is not installed")
	}
	cmd := exec.CommandContext(ctx, path, url)
	cmd.Env = keys.Environ(nil)
	cmd.WaitDelay = time.Second
	return cmd.Run()
}

// The inbox's messages: a pull request read, a flags read and a browser open
// that ended.
type (
	inboxPRsMsg   struct{ res inboxview.PRResult }
	inboxFlagsMsg struct {
		items    []inboxview.Item
		note     string
		requests []inboxview.Item // the waiting requests, read with the flags
		idle     []inboxview.IdleSpecialist
	}
	inboxOpenedMsg    struct{ err error }
	inboxDismissedMsg struct {
		key string
		err error
	}
)

// inboxOpenTimeout bounds the browser open.
const inboxOpenTimeout = 15 * time.Second

// inboxShowing reports whether the inbox is what the left side shows and
// takes the keys: it is open, the one screen shows, and no panel opened from
// : is in front.
func (m *Model) inboxShowing() bool {
	return m.inbox.Open && m.oneShowing() && !m.oneOverlayOpen()
}

// ---- what is in it ----

// inboxNeeds are the agents that need you, with the list's own test
// (oneNeedsYou, the pinned section's), over every project's rows with the
// folds ignored. Another machine's agents are in too, marked with its name
// (inboxRemoteNeed); a faint row of a machine that is not connected is not.
func (m *Model) inboxNeeds() []inboxview.Item {
	rows := m.agents.InboxRows()
	where := map[string]string{}
	for _, r := range rows {
		if r.Head && r.Remote == nil {
			where[r.ProjectID] = projectLabel(r)
		}
	}
	var out []inboxview.Item
	for _, r := range rows {
		if !oneNeedsYou(r) {
			continue
		}
		if r.Remote != nil {
			out = append(out, m.inboxRemoteNeed(r))
			continue
		}
		out = append(out, inboxview.Item{
			Kind: inboxview.KindNeeds, ID: "agent:" + r.Key, RowKey: r.Key,
			ProjectID: r.ProjectID, Project: where[r.ProjectID],
			Title: r.Name, Letter: m.agents.LabelOf(r.Key),
			Line: m.inboxQuestion(r), When: m.inbox.NeedsSince(r.Key),
		})
	}
	return out
}

// inboxQuestion is a needs-you agent's line: why it waits (when the state
// says more than "needs you") and the last line of its last message, where
// the question is.
func (m *Model) inboxQuestion(r agentsview.Row) string {
	var parts []string
	why := strings.TrimSpace(strings.TrimPrefix(r.State, "needs you"))
	if r.Session != nil && r.Session.Reason != "" && r.Session.Reason != "needs you" {
		why = r.Session.Reason
	}
	if why = strings.Trim(why, " ()"); why != "" {
		parts = append(parts, why)
	}
	// While it waits on a prompt Arbor has read, the line is what it asks
	// (the tool and the command), not its message from before.
	if asks := m.agents.WaitingSummary(r.Key); asks != "" {
		parts = append(parts, common.CleanLine(asks, 200))
	} else if r.Asks != "" {
		parts = append(parts, r.Asks)
	} else if last := inboxview.LastLine(m.agents.LastOf(r.Key), 200); last != "" {
		parts = append(parts, last)
	}
	return strings.Join(parts, " · ")
}

// inboxItems is the whole inbox in display order.
func (m *Model) inboxItems() []inboxview.Item {
	return m.inbox.Items(m.inboxNeeds(), append(m.inboxRetire(), m.leadFlags()...)...)
}

// ---- the reads ----

// inboxLoad reads the dismiss file once (a small file under the Arbor home).
func (m *Model) inboxLoad() {
	if m.inboxLoaded {
		return
	}
	m.inboxLoaded = true
	keys, err := m.ws.ReadInboxDismissed()
	m.inbox.Dismissed = keys
	if err != nil {
		m.inbox.FlagsNote = "the dismissed list can't be read: " + common.CleanLine(err.Error(), 80)
	}
}

// inboxTick starts the reads that are due: the flags (at most every few
// seconds) and the pull requests (at most every five minutes, or a minute
// when the inbox is being opened). opening is true on Tab, which
// read even where the background reads are off. Each read runs in a command.
func (m *Model) inboxTick(opening bool) tea.Cmd {
	if !opening && !inboxAuto && !m.inboxLive {
		return nil
	}
	m.inboxLoad()
	now := m.oneNow()
	ws := m.ws
	var cmds []tea.Cmd
	if m.inbox.FlagsDue(now, opening) {
		m.inbox.StartFlags(now)
		quiet, mem, userHome := m.inboxQuietSpecialists(), m.activityCopy(), m.userHome
		cmds = append(cmds, func() tea.Msg {
			idle := inboxview.ReadIdle(ws, quiet, mem, userHome)
			items, note := inboxview.ReadFlags(ws)
			reqs, reqNote := inboxview.ReadRequests(ws, now)
			if reqNote != "" {
				note = strings.TrimPrefix(note+"; "+reqNote, "; ")
			}
			return inboxFlagsMsg{items: items, note: note, requests: reqs, idle: idle}
		})
	}
	if m.inbox.PRDue(now, opening) || m.pipelineFlowDue() {
		m.inbox.StartPR(now)
		poller := inboxDefaultPoller
		if m.inboxPoller != nil {
			poller = *m.inboxPoller
		}
		poller.Flow = m.pipe.open
		if m.pipe.open {
			poller.MergedSince = m.pipelineCountFrom()
		}
		cmds = append(cmds, func() tea.Msg {
			var projects []inboxview.Project
			if all, err := ws.ListProjects(); err == nil {
				for _, p := range all {
					projects = append(projects, inboxview.Project{ID: p.ID, Name: p.Name, Dir: p.Path})
				}
			}
			return inboxPRsMsg{res: poller.Poll(context.Background(), projects)}
		})
	}
	return tea.Batch(cmds...)
}

// inboxAfterPoll runs after an agents poll: it stamps the agents that started
// needing you (newest first in the inbox).
func (m *Model) inboxAfterPoll() {
	var keys []string
	for _, it := range m.inboxNeeds() {
		keys = append(keys, it.RowKey)
	}
	m.inbox.SeeNeeds(keys, m.oneNow())
}

// inboxUpdate takes the inbox's messages. The bool is false for any other.
func (m *Model) inboxUpdate(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case inboxPRsMsg:
		m.inbox.TakePRs(msg.res)
		m.keepAtWord()
		return nil, true
	case inboxFlagsMsg:
		note := msg.note
		if note == "" && m.inbox.FlagsNote != "" && strings.HasPrefix(m.inbox.FlagsNote, "the dismissed list") {
			note = m.inbox.FlagsNote // keep saying the dismiss file was damaged
		}
		m.inbox.TakeFlags(msg.items, note)
		m.inbox.TakeRequests(msg.requests)
		m.inboxActivity.idle = msg.idle
		return m.inboxAutoStartWorkers(msg.requests), true
	case inboxRequestsMsg:
		if msg.refresh {
			return m.inboxRequestsCmd(), true // a write ended: read them again
		}
		m.inbox.TakeRequests(msg.items)
		return m.inboxAutoStartWorkers(msg.items), true
	case requestAnsweredMsg:
		return m.handleRequestAnswered(msg), true
	case requestLoadedMsg:
		return m.handleRequestLoaded(msg), true
	case requestModelsMsg:
		m.handleRequestModels(msg)
		return nil, true
	case inboxDismissedMsg:
		if msg.err != nil {
			m.inbox.Undismiss(msg.key)
			m.notice = "Couldn't save the dismiss, so it is back: " + common.CleanLine(msg.err.Error(), 80)
		}
		return nil, true
	case inboxOpenedMsg:
		if msg.err != nil {
			m.notice = "Couldn't open the pull request: " + common.CleanLine(msg.err.Error(), 80)
		}
		return nil, true
	}
	return nil, false
}

// ---- opening and closing ----

// inboxOpen shows the inbox in the list's place. The cursor starts on the
// agent the list's cursor is on when that one needs you, else where it was.
func (m *Model) inboxOpen() tea.Cmd {
	m.inbox.Open = true
	m.one.record = false
	if row, ok := m.agents.CursorRow(); ok && row.Remote == nil && oneNeedsYou(row) {
		m.inbox.Point("agent:" + row.Key)
	}
	m.inboxSyncAgents()
	return m.inboxTick(true)
}

func (m *Model) inboxSelectionIsListRow() bool {
	it, ok := m.inbox.Selected(m.inboxItems())
	row, on := m.agents.CursorRow()
	return ok && on && it.Kind == inboxview.KindNeeds && it.RowKey == row.Key
}

// inboxClose goes back to the list. The list's cursor stays where the inbox
// left it (on the last agent selected there).
func (m *Model) inboxClose() { m.inbox.Open = false }

// inboxSyncAgents puts the Agents cursor on the selected item's agent when it
// is an agent that needs you, so the preview the list reads for A follows
// the inbox's cursor.
func (m *Model) inboxSyncAgents() {
	it, ok := m.inbox.Selected(m.inboxItems())
	if !ok || it.Kind != inboxview.KindNeeds {
		return
	}
	if m.agents.PointIfListed(it.RowKey) { // never unfolds: only an action does (inboxPoint)
		m.one.onPinned = false
	}
}

// inboxFollowAgents moves the inbox's cursor onto the agent the list's cursor
// is on (after W), when the inbox lists it.
func (m *Model) inboxFollowAgents() {
	row, ok := m.agents.CursorRow()
	if !ok {
		return
	}
	for _, it := range m.inboxItems() {
		if it.Kind == inboxview.KindNeeds && it.RowKey == row.Key {
			m.inbox.Point(it.ID)
			return
		}
	}
}

// inboxMove moves the inbox's cursor.
func (m *Model) inboxMove(delta int) {
	m.inbox.Move(m.inboxItems(), delta)
	m.inboxSyncAgents()
}

// inboxMotions is the inbox for the vim motions (gg, G, Ctrl-d, / and j k
// with counts).
func (m *Model) inboxMotions() motionList {
	items := m.inboxItems()
	return motionList{
		size:   len(items),
		cursor: m.inbox.Cursor(items),
		jump: func(n int) {
			m.inbox.Jump(items, n)
			m.inboxSyncAgents()
		},
		step:  m.stepRepeatedly(m.inboxMove),
		label: func(n int) string { return items[n].Title + " " + items[n].Project },
		page:  m.halfPage(),
	}
}

// ---- the keys ----

// inboxKey is the inbox's keys while it is up. Every key that is not the
// inbox's is used up here (it would act on the list behind it), except the
// ones that work everywhere (W, the backtick, q; ? and : come before) and the
// agent letters, which show their agent as on the list.
func (m *Model) inboxKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	key := msg.String()
	if m.refuseInboxOnUnknownClaude(key) {
		return nil, true
	}
	switch key {
	case "tab":
		m.inboxClose()
	case "j", "down":
		m.inboxMove(1)
	case "k", "up":
		m.inboxMove(-1)
	case "enter":
		return m.inboxEnter(msg), true
	case "r", "A":
		return m.inboxAgentKey(msg), true
	case "o":
		return m.inboxOpenPR(), true
	case "x":
		return m.inboxDismiss(), true
	case "y", "n":
		if m.inboxAnswersOnRow() && m.answerRefused(msg) {
			return nil, true
		}
		return m.inboxRowAnswer(key), true
	case "p":
		return m.inboxPause(), true
	case "esc":
		cmd, used := m.agents.HandleKey(msg) // put the shown agent back, as on the list
		if !used && m.homeBack() {
			m.inboxClose() // opened from Home: Esc goes back there (homeAfterKey)
		}
		return cmd, true
	case nextUpKey, flipKey, "q":
		return nil, false
	default:
		switch {
		case ui.IsLabelKey(key):
			return m.agents.HandleKey(msg)
		case inboxAsOnList[key]:
			return m.oneScreenKey(msg)
		case inboxListRowKeys[key]:
			m.notice = "That key works on a row of the list; Tab goes back to it"
			return nil, true
		}
		return nil, false // as on the list: what works everywhere, or nothing
	}
	return nil, true
}

// inboxAsOnList are the list's keys that act on no row (Settings, Home, the
// dim lines, the list's width): in the inbox they do what they do on the list.
var inboxAsOnList = map[string]bool{",": true, homeOpenKey: true, "s": true, "<": true, ">": true}

// inboxListRowKeys are the list's keys that need a row of the list (start
// here, branch, fold, ship, pause, delete, move, diff, adopt, the brief, the
// folds, restore): the inbox has no such row, so they only say so.
var inboxListRowKeys = map[string]bool{
	"c": true, "b": true, "u": true, "P": true, "w": true, "d": true, "m": true,
	"D": true, "a": true, "e": true, " ": true, "z": true, "R": true,
}

// inboxPoint puts the Agents cursor on an agent's row for a key the list then
// handles. It says why not when the agent is gone.
func (m *Model) inboxPoint(rowKey string) bool {
	if !m.agents.PointAtAgent(rowKey) {
		m.notice = "That agent is not on the list any more"
		return false
	}
	m.one.onPinned = false
	return true
}

// inboxEnter is Enter on the selected item: the list's own Enter on the
// item's agent. A pull request's agent is its project's lead; a flag's is the
// agent of its tmux session.
func (m *Model) inboxEnter(msg tea.KeyMsg) tea.Cmd {
	it, ok := m.inbox.Selected(m.inboxItems())
	if !ok {
		m.notice = "Nothing is waiting for you"
		return nil
	}
	key := ""
	switch it.Kind {
	case inboxview.KindNeeds:
		key = it.RowKey
	case inboxview.KindPR:
		if key = m.inboxLeadOf(it.ProjectID); key == "" {
			m.notice = common.CleanLine(it.Project, 30) + " has no lead running, so Enter has nothing to show (o opens the pull request)"
			return nil
		}
	case inboxview.KindRequest:
		return m.inboxOpenRequest(it.RequestID)
	case inboxview.KindFlag:
		if it.Body != "" {
			return m.inboxOpenText(it) // Codex's answer: its details, not an agent
		}
		if key = m.inboxAgentIn(it.Session); key == "" {
			m.notice = "That agent is not running any more (x dismisses the flag)"
			return nil
		}
	}
	if !m.inboxPoint(key) {
		return nil
	}
	cmd, _ := m.agents.HandleKey(msg)
	return cmd
}

// inboxLeadOf is the row key of a project's lead when it runs here, "".
func (m *Model) inboxLeadOf(projectID string) string {
	if projectID == "" {
		return ""
	}
	for _, r := range m.agents.InboxRows() {
		if r.Remote == nil && !r.Worker && r.ProjectID == projectID && oneIsAgent(r) && m.agents.IsLead(r) {
			return r.Key
		}
	}
	return ""
}

// inboxAgentIn is the row key of the local agent in this tmux session, "".
func (m *Model) inboxAgentIn(session string) string {
	if session == "" {
		return ""
	}
	for _, r := range m.agents.InboxRows() {
		if r.Remote == nil && !r.Worker && r.TmuxName == session && oneIsAgent(r) {
			return r.Key
		}
	}
	return ""
}

// inboxAgentKey is r or A on the selected item: on an agent that needs you,
// exactly the list's r or A (the reply box, or the wait for a digit, which
// the list's handler then takes).
func (m *Model) inboxAgentKey(msg tea.KeyMsg) tea.Cmd {
	it, ok := m.inbox.Selected(m.inboxItems())
	if !ok || it.Kind != inboxview.KindNeeds {
		m.notice = msg.String() + " answers an agent that needs you; move onto one first"
		return nil
	}
	if it.Machine != "" {
		return m.remoteInboxKey(it.RowKey, msg.String())
	}
	if !m.inboxPoint(it.RowKey) {
		return nil
	}
	cmd, _ := m.agents.HandleKey(msg)
	m.agents.TagAnswerWait(answerWaitInbox)
	m.agents.TagAnswerMode(answerWaitInbox)
	return cmd
}

// inboxOpenPR is o: open the selected pull request in the browser, from the
// address gh gave, in a command.
func (m *Model) inboxOpenPR() tea.Cmd {
	it, ok := m.inbox.Selected(m.inboxItems())
	if !ok || it.Kind != inboxview.KindPR {
		m.notice = "o opens a pull request; move onto one first"
		return nil
	}
	url := it.URL
	if !inboxview.PRURLOK(url, it.Repo, it.Number) {
		m.notice = "gh gave no address for that pull request"
		return nil
	}
	open := openInBrowser
	if m.inboxOpener != nil {
		open = m.inboxOpener
	}
	m.notice = "Opening " + common.CleanLine(it.Repo, 60) + "#" + strconv.Itoa(it.Number) + " in the browser"
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), inboxOpenTimeout)
		defer cancel()
		return inboxOpenedMsg{err: open(ctx, url)}
	}
}

// inboxDismiss is x: put the selected flag or pull request away, in the
// dismiss file, so it stays away after a restart; it comes back when it has
// something new (a new failure, a new comment). It goes away at once; the
// file is written in a command (it may wait for another window's lock), and
// a write that failed brings it back with a notice.
func (m *Model) inboxDismiss() tea.Cmd {
	items := m.inboxItems()
	it, ok := m.inbox.Selected(items)
	switch {
	case !ok:
		m.notice = "Nothing to dismiss"
		return nil
	case it.Kind == inboxview.KindNeeds:
		m.notice = "An agent that needs you leaves the inbox by itself once it no longer does"
		return nil
	case !it.Dismissable():
		m.notice = "That can't be dismissed"
		return nil
	}
	ws, key, when := m.ws, it.Key, m.oneNow()
	at := m.inbox.Cursor(items)
	m.inbox.Dismiss(it.Key)
	switch { // the cursor goes to the next item, or the one before at the end
	case at+1 < len(items):
		m.inbox.Point(items[at+1].ID)
	case at > 0:
		m.inbox.Point(items[at-1].ID)
	}
	m.inboxSyncAgents()
	what := "on a new comment"
	switch {
	case it.Retire:
		what = "when it works and goes idle again"
	case strings.HasPrefix(it.ID, "brief:"):
		what = "once the brief changes and goes stale again"
	case strings.HasPrefix(it.ID, "context:"):
		what = "with its next conversation"
	case it.Kind == inboxview.KindFlag:
		what = "on a new failure"
	}
	m.notice = "Dismissed; it comes back " + what
	return func() tea.Msg { return inboxDismissedMsg{key: key, err: ws.DismissInbox(key, when)} }
}

// ---- drawing ----

// inboxHintContext is the bottom line's context for the selected item.
func (m *Model) inboxHintContext() string {
	it, ok := m.inbox.Selected(m.inboxItems())
	if !ok {
		return ui.HintInboxNone
	}
	switch it.Kind {
	case inboxview.KindNeeds:
		if m.inboxAnsweredInPane(it) {
			return ui.HintInboxNeedsPane
		}
		return ui.HintInboxNeeds
	case inboxview.KindPR:
		if m.inboxLeadOf(it.ProjectID) == "" {
			return ui.HintInboxPRNoLead
		}
		return ui.HintInboxPR
	case inboxview.KindRequest:
		return ui.HintInboxRequest
	case inboxview.KindFlag:
		if it.Retire {
			return ui.HintInboxRetire
		}
		return ui.HintInboxFlag
	}
	return ui.HintInboxNone
}

// inboxAnsweredInPane reports whether the agent of a needs-you item is of a
// program Arbor can't reply to, or an agent that asks a question Arbor has no numbered answer for
// (answered in its pane, never by Arbor), so r and A are not offered for it.
func (m *Model) inboxAnsweredInPane(it inboxview.Item) bool {
	k, _, ok := programs.OfKey(it.RowKey)
	if !ok {
		return false
	}
	if !k.Allows(programs.Reply) {
		return true
	}
	if k.IsOpenCode() {
		for _, r := range m.agents.InboxRows() {
			if r.Key == it.RowKey {
				return r.NeedsYou()
			}
		}
		return true
	}
	if k.Has(programs.NumberedAnswers) && !k.AnswersCardOnly() {
		return false
	}
	for _, r := range m.agents.InboxRows() {
		if r.Key == it.RowKey {
			return r.Asks != "" && !m.agents.AnswersWithDigit(r)
		}
	}
	return true
}

// inboxBarParts are the bottom line's keys while the inbox is up: Esc first
// while an agent is shown (or, opened from Home, "Esc back"), then the
// item's keys.
func (m *Model) inboxBarParts() []ui.Hint {
	var parts []ui.Hint
	if h := m.agents.ShownHint(); h.Key != "" {
		parts = append(parts, h)
	} else if m.homeBack() && m.homePlaceID() == "inbox" {
		parts = append(parts, ui.Hints("Esc back")...)
	}
	return append(parts, ui.InboxBarParts(m.inboxHintContext())...)
}

// inboxNeedsCount is how many agents and requests need you, for the bottom
// line's count.
func inboxNeedsCount(items []inboxview.Item) int {
	n := 0
	for _, it := range items {
		if it.Kind == inboxview.KindNeeds || it.Kind == inboxview.KindRequest {
			n++
		}
	}
	return n
}
