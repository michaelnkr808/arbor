package agentsview

import (
	"context"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/notify"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the bell and the macOS notification.
//
// The idea in plain words: after every poll Arbor compares the agents it saw
// last time with the agents it sees now. If one just started needing you, or
// finished, it taps you on the shoulder, so you hear about it even when you
// are in another workspace. Comparing two snapshots is a plain function
// (diffAgents) that can be tested without any terminal.
//
// Events are not sent from where they are noticed. They are queued in
// notifyState.pending, and Update sends them all at the end of the message it
// is handling (flushNotify). Sending is a tea.Cmd: the bell and osascript run
// on their own goroutine, so the screen never waits for them.
//
// Only names are ever sent: never the reason an agent waits, never its output.
// No log line is written for a notification.

const (
	// notifyTitle is the title of every notification.
	notifyTitle = "Arbor"
	// notifyQuiet is how long after startup nothing is sent. An agent still
	// waiting when it ends is told of then, once (alertWaiting).
	notifyQuiet = 10 * time.Second
)

// notifyState is everything the notifications remember.
type notifyState struct {
	Notifier  *notify.Notifier // nil means notifications are off for this run (tests)
	Now       func() time.Time // a field so tests can move the clock
	StartedAt time.Time
	Cfg       workspace.NotifyConfig // the last notify.json that was read
	Pending   []common.AgentEvent    // queued, sent at the end of Update
	CodexPrev common.AgentSet        // the Codex agents seen at the last poll
	// Screens is what the last poll read on the screens of the agents other
	// than Codex, and in a gap of a Codex question (settleScreens).
	Screens map[string]screenRead
	Moves   movesSeen
	reads   map[string]askRead
	asked   map[string]askedSoFar
	alerted map[string]workspace.Alerted
	waited  map[string]workspace.Alerted
}

// The fan-out. The diff below says what happened; what to do
// about it is a list of listeners on the model, so notifications and
// history each live in their own file and none of them edits the diff.
// Each listener is called, in the order registered, with every event of one
// poll, inside Update (so it may change the model, and must not block).
// New registers the notifications first; a later feature adds its own line to
// registerAgentListeners and its own file.

// registerAgentListeners is the one place the listeners are listed.
func (m *State) registerAgentListeners() {
	m.onAgentEvents = []common.AgentListener{
		m.notifyListener,  // notify.go: the bell and the macOS notification
		m.HistoryListener, // agents_history.go: one record per finished agent
		m.hooksListener,   // hooks.go: the person's own programs (hooks.json)
	}
}

// EmitAgentEvents gives the events of one poll to every listener.
func (m *State) EmitAgentEvents(events []common.AgentEvent) {
	if len(events) == 0 {
		return
	}
	for _, fn := range m.onAgentEvents {
		fn(events)
	}
}

// notifyListener is the notifications' listener: it queues the events that
// pass the rules (see queue).
func (m *State) notifyListener(events []common.AgentEvent) { m.queue(events) }

// EnableNotify turns on the bell and notifications with this notifier. The
// settings are read from notify.json now and again whenever an event is
// weighed, so editing the file takes effect without a restart.
func (m *State) EnableNotify(n *notify.Notifier) {
	m.notify = notifyState{Notifier: n, Now: time.Now, StartedAt: time.Now(), Cfg: workspace.DefaultNotifyConfig()}
	m.reloadNotifyConfig()
}

// reloadNotifyConfig re-reads notify.json. A damaged file keeps the last good
// settings (the file itself is left alone).
func (m *State) reloadNotifyConfig() {
	if cfg, err := m.host.Workspace().LoadNotify(); err == nil {
		m.notify.Cfg = cfg
	}
}

// ---- the diff ----

// agentsSeen records the sessions as the model knows them right now, and
// whether a poll has worked at all yet.
func (m *State) agentsSeen() (common.AgentSet, bool) {
	snap := common.AgentSet{}
	for _, s := range m.agents.Sessions {
		snap[s.ID] = common.AgentSnap{Name: m.agentName(s), Tmux: m.tmuxNameOf(s.ID), State: s.State}
	}
	return snap, m.agents.Polled
}

// codexSeen records the Codex agents, and the agents of every other program
// whose screen states count (countsScreen), as the model knows them right now. It is
// kept apart from agentsSeen because handlePoll stores the Codex answer
// before it takes the Claude snapshot; the notifications therefore keep their
// own copy of the last Codex snapshot (notifyState.codexPrev).
func (m *State) codexSeen() common.AgentSet {
	snap := common.AgentSet{}
	claude := m.claudeTmuxNames()
	for _, p := range m.agents.CodexPanes {
		if !claude[p.Name] { // a session that hosts a Claude agent is that agent
			snap[programs.CodexKey(p.Name)] = common.AgentSnap{Name: common.CleanLine(p.Name, common.MaxTitleRunes), Tmux: p.Name, State: CodexAsState(p.State), Codex: true, Question: questionSeen(p), Unread: p.Unread || m.agents.PanesUnread}
		}
	}
	for _, p := range slices.Concat(m.agents.OpenCodePanes, m.agents.BasicPanes) {
		if k := programs.ByRuntime(p.Runtime); !claude[p.Name] && countsScreen(k) {
			snap[k.RowKey(p.Name)] = common.AgentSnap{Name: common.CleanLine(p.Name, common.MaxTitleRunes), Tmux: p.Name, State: CodexAsState(p.State), Codex: true, Failed: p.Failed, Question: questionSeen(p), Unread: p.Unread || m.agents.PanesUnread, Told: p.told, Looked: p.looked, Ends: p.ends}
		}
	}
	return snap
}

// CodexAsState puts a Codex agent's screen state into the words the diff
// uses for every agent.
func CodexAsState(state CodexState) claudecode.State {
	switch state {
	case CodexNeedsYou:
		return claudecode.StateNeedsYou
	case CodexIdle:
		return claudecode.StateIdle
	case CodexStarting:
		return stateStarting
	case CodexWorking:
		// working is the fallback below
	}
	return claudecode.StateWorking
}

// stateStarting is a Codex screen with no evidence of work yet. Only a real
// working mark makes a later idle count as a finish.
const stateStarting claudecode.State = "starting"

// hasEnded reports whether a session has ended: done, stopped, or failed
// (ended with an error).
func hasEnded(s claudecode.State) bool {
	return s == claudecode.StateDone || s == claudecode.StateStopped || s == claudecode.StateFailed
}

// DiffAgents compares two snapshots and says what changed that the user
// should hear about:
//   - an agent that was there before and now needs you, or asks another
//     question than the one it waited with;
//   - an agent in a tmux session that is now done or stopped, or has gone
//     from the list after being seen;
//   - an agent in a tmux session that failed (ended with an error).
//
// Each agent ends once: done, stopped or failed after another of them, or
// leaving the list after it, says nothing more.
//
// Agents new in next are not reported: Arbor cannot tell "just started" from
// "the list hiccuped", and a new agent's first wait shows up next poll.
func DiffAgents(prev, next common.AgentSet) []common.AgentEvent {
	var events []common.AgentEvent
	for _, id := range sortedIDs(next) {
		now := next[id]
		was, seen := prev[id]
		if !seen {
			continue
		}
		if now.Codex {
			events = append(events, diffCodex(id, was, now)...)
			continue
		}
		tmux := now.Tmux
		if tmux == "" {
			tmux = was.Tmux // a finished session may have lost its tmux mapping
		}
		switch {
		case now.State == claudecode.StateNeedsYou && (was.State != claudecode.StateNeedsYou || now.Another):
			events = append(events, common.AgentEvent{Kind: common.EventNeedsYou, Text: now.Name + " needs you", Name: now.Name, Tmux: tmux, Key: rowKeyOf(id)})
		case tmux != "" && hasEnded(now.State) && !hasEnded(was.State):
			kind, text := common.EventFinished, now.Name+" finished"
			if now.State == claudecode.StateStopped {
				kind = common.EventEnded
			}
			if now.State == claudecode.StateFailed {
				kind, text = common.EventFailed, now.Name+" failed"
			}
			events = append(events, common.AgentEvent{Kind: kind, Text: text, Name: now.Name, Tmux: tmux, Key: rowKeyOf(id)})
		}
	}
	// The tmux sessions that still hold a running Claude agent. /clear and
	// /resume give the agent a new conversation id, so it leaves the list under
	// the old id and shows up under a new one in the same session: that is the
	// same agent going on, not one that ended.
	running := map[string]bool{}
	for _, now := range next {
		if now.Tmux != "" && !now.Codex && !hasEnded(now.State) {
			running[now.Tmux] = true
		}
	}
	for _, id := range sortedIDs(prev) {
		was := prev[id]
		// An agent that had already ended said "finished" once; vanishing
		// from the list later must not say it again.
		announcedFailed := was.Failed && was.State != claudecode.StateWorking
		if _, still := next[id]; !still && was.Tmux != "" && !hasEnded(was.State) && !announcedFailed && !running[was.Tmux] {
			events = append(events, common.AgentEvent{Kind: common.EventEnded, Text: was.Name + " finished", Name: was.Name, Tmux: was.Tmux, Key: rowKeyOf(id)})
		}
	}
	return events
}

// diffCodex is diffAgents for one Codex agent: it needs you when it just
// started asking for an approval or asks a different one, and it finished
// when it went from working to idle (its answer is on screen) or reported the
// end of a turn no poll saw it work on (hearEnds).
func diffCodex(id string, was, now common.AgentSnap) []common.AgentEvent {
	var events []common.AgentEvent
	for _, end := range now.Ends {
		events = append(events, turnEndEvent(id, now, end.Failed, end.At))
	}
	switch {
	case now.State == claudecode.StateNeedsYou && (was.State != claudecode.StateNeedsYou || now.Another):
		events = append(events, common.AgentEvent{Kind: common.EventNeedsYou, Text: now.Name + " needs you", Name: now.Name, Tmux: now.Tmux, Key: id})
	case now.State == claudecode.StateIdle && was.State == claudecode.StateWorking:
		events = append(events, turnEndEvent(id, now, now.Failed, time.Time{}))
	}
	return events
}

func turnEndEvent(id string, now common.AgentSnap, failed bool, unseen time.Time) common.AgentEvent {
	kind, text := common.EventFinished, now.Name+" finished"
	if failed {
		kind, text = common.EventFailed, now.Name+" failed"
	}
	return common.AgentEvent{Kind: kind, Text: text, Name: now.Name, Tmux: now.Tmux, Key: id, Ended: unseen}
}

// screenGapPolls is how many polls in a row a screen may be unreadable before
// the state read before the gap no longer stands for it.
const screenGapPolls = 3

// screenRead is what one poll read on an agent's screen, for settleScreens:
// whether it read idle, and for how many polls in a row it read nothing.
type screenRead struct {
	idle bool
	gap  int
}

// settleScreens evens out, in next, the states read from the screens of the
// agents other than Codex (of Codex only a gap in a question that was read),
// so a flicker says nothing. A state the agent reported itself (Told) is
// taken as it is. For the others:
//   - a screen that reads nothing (a box half drawn, a dialog over the status
//     row) keeps the state of the poll before for up to screenGapPolls polls
//     in a row, so a question that comes back after a short gap is the same
//     question, and working, a gap, then idle is still a finish; a working or
//     idle read in between ends a question at once, so a new one rings;
//   - after working, idle counts only at its second read in a row, so a
//     short pause between two steps of a session does not say "finished";
//     until then working stands.
func (n *notifyState) settleScreens(prev, next common.AgentSet) {
	reads := map[string]screenRead{}
	for id, now := range next {
		was, seen := prev[id]
		if programs.IsCodexKey(id) && (now.State != stateStarting || was.Question == "") {
			continue
		}
		last, read := n.Screens[id], screenRead{}
		if now.Told {
			reads[id] = screenRead{idle: now.State == claudecode.StateIdle}
			continue
		}
		if now.State == stateStarting {
			read.gap = last.gap + 1
			if seen && read.gap <= screenGapPolls {
				now.State = was.State
			}
			now.Failed = was.Failed
		}
		if now.State == claudecode.StateIdle {
			read.idle = true
			if !last.idle && seen && was.State == claudecode.StateWorking {
				now.State = was.State
			}
		}
		reads[id] = read
		next[id] = now
	}
	n.Screens = reads
}

func questionSeen(p CodexPane) string {
	if p.State != CodexNeedsYou {
		return ""
	}
	return questionAsked(p)
}

func settleQuestions(prev, next common.AgentSet) {
	for id, now := range next {
		was, read := prev[id], now.Question
		now.Question = was.Question
		switch {
		case now.State != claudecode.StateNeedsYou:
			now.Question = ""
		case was.Question == "":
			now.Question = read
		case now.Unread:
			now.Waiting = was.Waiting
		case read == "" || sameAsk(was.Question, read) || rowsWithin(read, was.Question):
		case !sameAsk(was.Waiting, read):
			now.Waiting = read
		default:
			now.Question, now.Another = read, !rowsWithin(was.Question, read)
		}
		next[id] = now
	}
}

type askedSoFar struct {
	waiting askRead
	told    []askRead
}

func (n *notifyState) settleAsks(next common.AgentSet) {
	asked := map[string]askedSoFar{}
	for id, now := range next {
		if now.State != claudecode.StateNeedsYou {
			continue
		}
		was, seen := n.asked[id]
		read, ok := n.reads[id]
		if !ok {
			if seen {
				asked[id] = was
			}
			continue
		}
		waited := was.waiting
		was.waiting = askRead{}
		held := slices.IndexFunc(was.told, func(told askRead) bool {
			return told.same(read) || told.size == read.size && rowsWithin(read.about, told.about)
		})
		grew := slices.IndexFunc(was.told, func(told askRead) bool {
			return told.size == read.size && rowsWithin(told.about, read.about)
		})
		switch {
		case read.about == "":
		case len(was.told) == 0:
			was.told = []askRead{read}
		case held >= 0 && was.told[held].size == read.size:
		case waited.size != read.size || !waited.same(read):
			was.waiting = read
		case held >= 0:
			was.told[held] = read
		case grew >= 0:
			was.told[grew] = read
		default:
			was.told = append(was.told, read)
			now.Another = true
			next[id] = now
		}
		asked[id] = was
	}
	n.asked, n.reads = asked, nil
}

func (r askRead) same(other askRead) bool {
	if r.size == other.size {
		return sameAsk(r.about, other.about)
	}
	title, rest, _ := strings.Cut(r.about, "\n")
	otherTitle, otherRest, _ := strings.Cut(other.about, "\n")
	a, b := unwrapped(rest), unwrapped(otherRest)
	if unwrapped(title)+a == unwrapped(otherTitle)+b {
		return true
	}
	return title == otherTitle && a != "" && b != "" && (strings.HasSuffix(a, b) || strings.HasSuffix(b, a))
}

var claudeEditAsk = regexp.MustCompile(`Doyouwantto(makethisedit|overwrite)`)

func unwrapped(text string) string {
	text = strings.ReplaceAll(strings.Join(strings.Fields(text), ""), "│", "")
	if claudeEditAsk.MatchString(text) {
		return strings.NewReplacer("+", "", "-", "").Replace(text)
	}
	return text
}

func sameAsk(a, b string) bool {
	x, y := []rune(strings.TrimSpace(a)), []rune(strings.TrimSpace(b))
	for len(x) > 0 && len(y) > 0 {
		gapX, gapY := leadingSpace(x), leadingSpace(y)
		wrapped := slices.Contains(x[:gapX], '\n') || slices.Contains(y[:gapY], '\n')
		if !wrapped && (gapX > 0) != (gapY > 0) {
			return false
		}
		x, y = x[gapX:], y[gapY:]
		if x[0] != y[0] {
			return false
		}
		x, y = x[1:], y[1:]
	}
	return len(x) == 0 && len(y) == 0
}

func leadingSpace(text []rune) int {
	n := 0
	for n < len(text) && unicode.IsSpace(text[n]) {
		n++
	}
	return n
}

func rowsWithin(part, whole string) bool {
	left := strings.Split(part, "\n")
	for _, row := range strings.Split(whole, "\n") {
		if len(left) > 0 && row == left[0] {
			left = left[1:]
		}
	}
	return len(left) == 0
}

// rowKeyOf is the Agents list's row key of a snapshot id: the id of an agent
// whose screen is read (Codex, OpenCode) is already its key
// ("<program>:<tmux name>"), a Claude session's is its id.
func rowKeyOf(id string) string {
	if k, _, ok := programs.OfKey(id); ok && !k.IsClaudeCode() {
		return id
	}
	return programs.ClaudeKey(id)
}

// sortedIDs lists the ids of an agentSet in order, so events come out in a steady order.
func sortedIDs(s common.AgentSet) []string {
	ids := make([]string, 0, len(s))
	for id := range s {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// ---- queueing and sending ----

// queueAgentEvents is called after a poll whose Claude Code list was taken
// in. prev is what the model knew before it, and hadPolled whether any such
// poll had worked then. The very first one says nothing about Claude agents
// (there is nothing to compare). It returns what it found, the screen-read
// agents' events included (screenEvents); handlePoll gives it, with the quiet
// events, to every listener once (see emitAgentEvents).
func (m *State) queueAgentEvents(prev common.AgentSet, hadPolled bool) []common.AgentEvent {
	screens := m.screenEvents()
	next, _ := m.agentsSeen()
	m.notify.settleAsks(next)
	if !hadPolled {
		return screens
	}
	return append(DiffAgents(prev, next), screens...)
}

// screenEvents compares the Codex agents, and the other agents whose screen
// states count, with the last poll and says what changed. handlePoll calls it
// on every poll, whatever Claude Code's list did, so these agents ring the
// same when Claude Code fails, lists nothing or is not installed.
func (m *State) screenEvents() []common.AgentEvent {
	next := m.codexSeen()
	prev := m.notify.CodexPrev
	m.notify.settleScreens(prev, next)
	m.keepWorking(prev, next)
	m.notify.hearEnds(prev, next)
	settleQuestions(prev, next)
	m.notify.Moves.before = prev
	m.notify.CodexPrev = next
	return DiffAgents(prev, next)
}

// queue keeps the events that pass the rules: notifications on, past the
// quiet start, not muted, and
// not a kind of notice that was switched off (Settings, Notifications).
func (m *State) queue(events []common.AgentEvent) {
	n := &m.notify
	if n.Notifier == nil || len(events) == 0 || n.Now().Sub(n.StartedAt) < notifyQuiet {
		return
	}
	m.reloadNotifyConfig()
	if !n.Cfg.Enabled {
		return
	}
	own := m.ownSessionToSkip()
	for _, ev := range events {
		switch {
		case ev.Moved || m.heldBack(ev, own):
		case ev.Kind == common.EventQuiet && !n.Cfg.QuietNotices:
		default:
			n.Pending = append(n.Pending, ev)
		}
	}
}

// ownSessionToSkip is the tmux session whose events are left out, "" for
// none. An agent in another pane of Arbor's session can be answered like any
// other, so it notifies like any other. Only when tmux does not say which
// pane is Arbor's is the whole session left out (any pane of it could be
// Arbor; Arbor itself is never an agent with events).
func (m *State) ownSessionToSkip() string {
	if m.ownPane() == "" {
		return m.agents.OwnSession
	}
	return ""
}

// heldBack reports whether an event is kept from the bell and the hooks
// alike: one in the session left out (ownSessionToSkip), or of a muted agent
// (notify.json, as last read).
func (m *State) heldBack(ev common.AgentEvent, own string) bool {
	return own != "" && ev.Tmux == own || ev.Name != "" && m.notify.Cfg.IsMuted(ev.Name)
}

// FlushNotify turns the queued events into commands, one per event, and
// empties the queue. Update calls it after every message.
func (m *State) FlushNotify() tea.Cmd {
	n := &m.notify
	if len(n.Pending) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	for _, ev := range n.Pending {
		cmds = append(cmds, sendNotification(n.Notifier, ev.Text))
	}
	n.Pending = nil
	return tea.Batch(cmds...)
}

// sendNotification is a tea.Cmd: a function Bubbletea runs on its own
// goroutine. It rings the bell once and posts one notification, then returns
// nil because nobody needs to hear how it went. A failed notification is not
// worth interrupting the user for.
func sendNotification(n *notify.Notifier, text string) tea.Cmd {
	return func() tea.Msg {
		_ = n.Alert(context.Background(), notifyTitle, text)
		return nil
	}
}

// ---- the m key ----

// agentsToggleMute is m in the Agents view: mute the selected agent, or
// unmute it when it is muted. The choice is saved in notify.json.
func (m *State) agentsToggleMute() {
	row, ok := m.CursorRow()
	name := ""
	switch {
	case !ok:
		return
	case row.Session != nil:
		name = m.agentName(*row.Session)
	case row.TmuxName != "":
		name = common.CleanLine(row.TmuxName, common.MaxTitleRunes)
	default:
		m.host.SetNotice(":mute mutes notifications for an agent. This row is not one")
		return
	}
	// Decided and saved under notify.json's lock, on the file as it is now
	// (another window may have muted or unmuted it meanwhile).
	muteIt := false
	cfg, err := m.host.Workspace().UpdateNotify(func(c *workspace.NotifyConfig) {
		muteIt = !c.IsMuted(name)
		*c = c.WithMuted(name, muteIt)
	})
	if err != nil {
		m.host.SetNotice("Could not save notify.json: " + common.CleanLine(err.Error(), 120))
		return
	}
	m.notify.Cfg = cfg
	if muteIt {
		m.host.SetNotice("Muted " + name)
	} else {
		m.host.SetNotice("Unmuted " + name)
	}
}
