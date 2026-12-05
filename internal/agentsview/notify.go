package agentsview

import (
	"context"
	"sort"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/notify"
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
	// notifyQuiet is how long after startup nothing is sent, so agents that
	// were already waiting when Arbor opened don't make a noise.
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

// codexSeen records the Codex agents as the model knows them right now. It is
// kept apart from agentsSeen because handlePoll stores the Codex answer
// before it takes the Claude snapshot; the notifications therefore keep their
// own copy of the last Codex snapshot (notifyState.codexPrev).
func (m *State) codexSeen() common.AgentSet {
	snap := common.AgentSet{}
	claude := m.claudeTmuxNames()
	for _, p := range m.agents.CodexPanes {
		if !claude[p.Name] { // a session that hosts a Claude agent is that agent
			snap["codex:"+p.Name] = common.AgentSnap{Name: common.CleanLine(p.Name, common.MaxTitleRunes), Tmux: p.Name, State: CodexAsState(p.State), Codex: true}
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

// hasEnded reports whether a session has ended.
func hasEnded(s claudecode.State) bool {
	return s == claudecode.StateDone || s == claudecode.StateStopped
}

// DiffAgents compares two snapshots and says what changed that the user
// should hear about:
//   - an agent that was there before and now needs you;
//   - an agent in a tmux session that is now done or stopped, or has gone
//     from the list after being seen.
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
			events = append(events, diffCodex(was, now)...)
			continue
		}
		tmux := now.Tmux
		if tmux == "" {
			tmux = was.Tmux // a finished session may have lost its tmux mapping
		}
		switch {
		case now.State == claudecode.StateNeedsYou && was.State != claudecode.StateNeedsYou:
			events = append(events, common.AgentEvent{Kind: common.EventNeedsYou, Text: now.Name + " needs you", Name: now.Name, Tmux: tmux})
		case tmux != "" && hasEnded(now.State) && !hasEnded(was.State):
			kind := common.EventFinished
			if now.State == claudecode.StateStopped {
				kind = common.EventEnded
			}
			events = append(events, common.AgentEvent{Kind: kind, Text: now.Name + " finished", Name: now.Name, Tmux: tmux})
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
		if _, still := next[id]; !still && was.Tmux != "" && !hasEnded(was.State) && !running[was.Tmux] {
			events = append(events, common.AgentEvent{Kind: common.EventEnded, Text: was.Name + " finished", Name: was.Name, Tmux: was.Tmux})
		}
	}
	return events
}

// diffCodex is diffAgents for one Codex agent: it needs you when it just
// started asking for an approval, and it finished when it went from working
// to idle (its answer is on screen).
func diffCodex(was, now common.AgentSnap) []common.AgentEvent {
	switch {
	case now.State == claudecode.StateNeedsYou && was.State != claudecode.StateNeedsYou:
		return []common.AgentEvent{{Kind: common.EventNeedsYou, Text: now.Name + " needs you", Name: now.Name, Tmux: now.Tmux}}
	case now.State == claudecode.StateIdle && was.State == claudecode.StateWorking:
		return []common.AgentEvent{{Kind: common.EventFinished, Text: now.Name + " finished", Name: now.Name, Tmux: now.Tmux}}
	}
	return nil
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

// queueAgentEvents is called after a poll was taken in. prev is what the
// model knew before it, and hadPolled whether any poll had worked then. The
// very first successful poll says nothing (there is nothing to compare).
// It returns what it found; handlePoll gives it, with the quiet events, to
// every listener once (see emitAgentEvents).
func (m *State) queueAgentEvents(prev common.AgentSet, hadPolled bool) []common.AgentEvent {
	nextCodex := m.codexSeen()
	prevCodex := m.notify.CodexPrev
	m.notify.CodexPrev = nextCodex // remembered whether or not anything is sent
	if !hadPolled {
		return nil
	}
	next, _ := m.agentsSeen()
	return append(DiffAgents(prev, next), DiffAgents(prevCodex, nextCodex)...)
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
	// An agent in another pane of Arbor's session can be answered like any
	// other, so it notifies like any other. Only when tmux does not say which
	// pane is Arbor's is the whole session left out (any pane of it could be
	// Arbor; Arbor itself is never an agent with events).
	own := ""
	if m.ownPane() == "" {
		own = m.agents.OwnSession
	}
	for _, ev := range events {
		switch {
		case own != "" && ev.Tmux == own:
		case ev.Name != "" && n.Cfg.IsMuted(ev.Name):
		case ev.Kind == common.EventQuiet && !n.Cfg.QuietNotices:
		default:
			n.Pending = append(n.Pending, ev)
		}
	}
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
		m.host.SetNotice(":mute mutes notifications for a Claude Code agent. This row is not one")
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
