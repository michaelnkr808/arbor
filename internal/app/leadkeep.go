package app

import (
	"context"
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file keeps the leads sharp: the stale-brief nudge and the two lead
// flags of the inbox (inboxview/leads.go has the words).
//
// The idea in plain words: a lead that has worked for days while its brief
// stayed the same gets one typed line asking it to update the brief, at most
// once a day. "Worked" is what the retirement flags read for a specialist:
// this window's stamps and the activity file, and the last time its own
// files show it at work (its Claude transcript, or another program's context
// figure). The line goes in only through the autopilot's
// checked path (autopilotSender: an idle lead at an empty input box, never
// clearing the box; a paste left in the box blocks that pane, said once), and
// never while an autopilot run owns that agent or a :close is working on it.
// A lead that is busy is tried again on a later poll. Who was nudged when
// lives in lead-nudges.json, claimed under a lock before anything is typed,
// so two Arbor windows never both type. Arbor never edits a brief.

// How often the leads are read (and maybe nudged), how often one lead is
// nudged at most, and how long a failed try waits before the next.
const (
	leadKeepEvery  = time.Minute
	leadNudgeEvery = 24 * time.Hour
	leadNudgeRetry = 2 * time.Minute
	leadLookWait   = 10 * time.Second
)

// leadKeepAuto turns the reads on after each agents poll. TestMain turns it
// off, so no test types into a pane unless it asks (leadKeepLive).
var leadKeepAuto = true

// leadKeepState is the leads' last read in this window.
type leadKeepState struct {
	busy  bool
	at    time.Time // when the last read started
	facts []inboxview.LeadFact
	// saidLeft is the panes whose "a paste was left in the box" was said
	// (one reason, one notice).
	saidLeft map[string]bool
	live     bool // read even with leadKeepAuto off (tests)
}

// leadKeepMsg is what a read (and its nudges) found and did.
type leadKeepMsg struct {
	facts  []inboxview.LeadFact
	events []projectLine // daily-log lines: a nudge typed, under the lead's project
	left   []string      // panes where Arbor's paste was left in the box
	typed  []string      // panes a nudge went into (a later left paste is said again)
}

// leadTarget is how a lead can be typed into, from the last poll.
type leadTarget struct {
	target autopilot.Target
	usable bool // a running agent of a program that may lead, which Arbor may type into
	idle   bool
	held   func(context.Context, autopilot.Target) (line string, asks bool)
}

// leadRows are the running local leads of every project, as :restart lists
// them, with the row each is.
func (m *Model) leadRows() []agentsview.RestartRow {
	var out []agentsview.RestartRow
	seen := map[string]bool{}
	for _, r := range m.driveRows() {
		if r.ProjectID == "" || r.Worker || r.NodeRow || !programs.ByRuntime(r.Runtime).Allows(programs.Lead) || seen[r.ProjectID] {
			continue
		}
		lead := m.agents.LeadOf(r.ProjectID)
		if lead == "" || !(workspace.SameAgentName(lead, r.TmuxName) || workspace.SameAgentName(lead, r.Name)) {
			continue
		}
		seen[r.ProjectID] = true
		out = append(out, r)
	}
	return out
}

func leadUsable(r agentsview.RestartRow, ownPane string) (autopilot.Target, string) {
	name := common.Quoted(r.Name)
	switch k := programs.ByRuntime(r.Runtime); {
	case !k.Allows(programs.Lead):
		return autopilot.Target{}, name + " can't lead: " + k.Rule(programs.Lead).Reason
	case processUnknown(r):
		return autopilot.Target{}, name + " " + processUnknownWhy
	}
	return autopilotTargetOf(r, ownPane)
}

func leadNeverTyped(r agentsview.RestartRow, ownPane string) string {
	switch {
	case ownPane != "" && r.Pane == ownPane, ownPane == "" && r.OwnHost:
		return inboxview.NudgeCant + "it runs in the tmux session Arbor is in"
	case r.TmuxName == "" || r.Pane == "":
		return inboxview.NudgeCant + "it is not in a tmux pane Arbor can type into"
	}
	return ""
}

const leadUndrivenNote = " Arbor did not start it, so Arbor can't nudge or drive it."

func (m *Model) cursorUndriven() string {
	row, ok := m.agents.CursorRow()
	if !ok || row.Key == "" {
		return ""
	}
	for _, r := range m.driveRows() {
		if r.Key == row.Key && processUnknown(r) && programs.ByRuntime(r.Runtime).Allows(programs.Lead) {
			return leadName(r)
		}
	}
	return ""
}

// leadName is the name a lead row is the lead under (its tmux session, else
// its name), as agentsview's leadAgentName.
func leadName(r agentsview.RestartRow) string {
	if r.TmuxName != "" {
		return r.TmuxName
	}
	return r.Name
}

func agentSeriesName(r agentsview.RestartRow, asked string) string {
	name := leadName(r)
	if asked == "" {
		return tmuxdesk.PlainName(name)
	}
	if p := tmuxdesk.ClashPlainName(name, asked); p != "" {
		return p
	}
	return name
}

func (m *Model) askedNameOf(r agentsview.RestartRow) string {
	if n := m.tv.ClaudeNodeFor(r.ListID); n != nil && n.AskedName != "" {
		return n.AskedName
	}
	if r.Outside {
		return leadName(r)
	}
	return ""
}

func (m *Model) askedYou(key string) bool { return m.agents.AskedYou(key) }

// leadActive reports whether a lead row works now: working, needing you, or
// with workers of its own still going.
func leadActive(r agentsview.RestartRow) bool {
	return r.State == "working" || r.State == "needs-you" || r.LiveWorkers > 0
}

// leadSend is the checked typing path every lead message goes through (the
// nudge, :close's "/close" and a lead's first message): the autopilot's own sender, one per
// window, so a paste left in a box blocks that pane for all of them. nil
// without a desk that may type. Tests replace it (leadSendFn).
func (m *Model) leadSend() func(ctx context.Context, t autopilot.Target, text string) error {
	if m.leadSendFn != nil {
		return m.leadSendFn
	}
	if s := m.leadSender(); s != nil {
		return s.Send
	}
	return nil
}

func (m *Model) leadSender() *autopilotSender {
	d := m.sweepDesk()
	if d == nil {
		return nil
	}
	if m.autopilot.sender == nil {
		m.autopilot.sender = newAutopilotSender(d)
		if m.ws != nil {
			m.autopilot.sender.home = m.ws.Home()
		}
	}
	return m.autopilot.sender
}

// leadKeepTick reads the leads after a poll, at most every leadKeepEvery, and
// nudges the stale ones that may be typed into, in a command.
func (m *Model) leadKeepTick() tea.Cmd {
	k := &m.leadKeep
	if k.busy || (!leadKeepAuto && !k.live) {
		return nil
	}
	now := m.oneNow()
	if !k.at.IsZero() && now.Sub(k.at) < leadKeepEvery && !k.at.After(now) {
		return nil
	}
	rows := m.leadRows()
	if len(rows) == 0 {
		k.facts = nil
		return nil
	}
	k.busy, k.at = true, now
	var seen []inboxview.LeadSeen
	targets := map[string]leadTarget{}
	var held func(context.Context, autopilot.Target) (string, bool)
	sender := m.leadSender()
	if sender != nil {
		held = sender.nudgeHeld
	}
	for _, r := range rows {
		s := leadSeenOf(r, agentSeriesName(r, m.askedNameOf(r)), m.autopilotProjectName(r), m.agents.Inner().Tokens[r.Key])
		s.Undriven, s.Asking = processUnknown(r), r.State == "needs-you" || m.askedYou(r.Key)
		s.Held = leadNeverTyped(r, m.agents.OwnPane())
		seen = append(seen, s)
		t, why := leadUsable(r, m.agents.OwnPane())
		if sender != nil && why == "" {
			sender.answerIn(t.Pane, m.agents.AnswerFile(r.Key))
		}
		targets[r.Key] = leadTarget{target: t, usable: why == "", held: held, idle: r.State == "idle" && !r.Unread && r.LiveWorkers == 0 && !r.Startup && !m.agents.Inner().TokensWait[r.Key] && !m.askedYou(r.Key)}
	}
	days := m.keys.settings.LeadBriefStaleAfter()
	for _, key := range m.closeKeys() {
		delete(targets, key) // :close types into it itself (close_project.go: every close under way or queued)
	}
	ws, mem, userHome, send := m.ws, m.activityCopy(), m.userHome, m.leadSend()
	return func() tea.Msg { return leadKeepRun(ws, seen, targets, mem, userHome, now, days, send) }
}

func leadSeenOf(r agentsview.RestartRow, plain, project string, fig tokens.Figure) inboxview.LeadSeen {
	s := inboxview.LeadSeen{Key: r.Key, Name: leadName(r), Plain: plain, TmuxName: r.TmuxName, ProjectID: r.ProjectID,
		Project: project, Cwd: r.Cwd, SessionID: r.SessionID, Runtime: r.Runtime, Seen: fig.LastActive}
	if _, ok := fig.Percent(); ok {
		s.Used, s.HasUsed = float64(fig.Tokens)/float64(fig.Window), true
	}
	return s
}

// leadKeepRun is the read and the nudges, off the UI thread.
func leadKeepRun(ws *workspace.Workspace, seen []inboxview.LeadSeen, targets map[string]leadTarget, mem map[string]time.Time,
	userHome string, now time.Time, days int, send func(context.Context, autopilot.Target, string) error) leadKeepMsg {
	out := leadKeepMsg{facts: inboxview.ReadLeads(ws, seen, mem, userHome)}
	if days <= 0 || send == nil {
		return out
	}
	run, err := autopilot.Store{Home: ws.Home()}.Load()
	if err != nil {
		return out // the autopilot's file can't be read: it may own any of them, so nothing is typed
	}
	for i := range out.facts {
		f := &out.facts[i]
		tg, ok := targets[f.Key]
		if !ok || !tg.usable || !tg.idle || !inboxview.BriefStale(*f, days, now) {
			continue
		}
		if run.Active() && (run.Target.Pane == tg.target.Pane || workspace.SameAgentName(run.Target.Session, tg.target.Session)) {
			continue // the autopilot owns it: only it types there
		}
		// The claim check and the typing hold the typing lock, so a :close
		// (of any window) can't claim the lead and type in between.
		lock, err := ws.TypingLock(typingLockWait)
		if err != nil {
			continue // another window types: a later read tries again
		}
		// A claim file that can't be read holds nothing here, as for the row
		// keys (closeHeldUnread): the nudge is one line typed into an idle
		// lead, so it goes on; only a claim that is read silences it.
		if claims, err := ws.CloseClaimsHealed(now); err == nil {
			if _, held := workspace.FindCloseClaim(claims, tg.target.Session, tg.target.Pane); held {
				lock.Release()
				continue // a :close (in any window) holds it
			}
		}
		if tg.held != nil {
			ctx, cancel := context.WithTimeout(context.Background(), leadLookWait)
			line, asks := tg.held(ctx, tg.target)
			cancel()
			if line != "" {
				f.Held, f.Asking = line, asks
				lock.Release()
				continue
			}
		}
		// The day's nudge is recorded before anything is typed.
		key := inboxview.NudgeKey(f.LeadSeen)
		if claimed, err := ws.ClaimLeadNudge(key, now, leadNudgeEvery, leadNudgeRetry); err != nil || !claimed {
			if f.Nudge.Draft {
				f.Held = inboxview.NudgeWaits + tmuxdesk.HeldByDraft
			}
			lock.Release()
			continue
		}
		n := inboxview.BriefDays(*f, now)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err = send(ctx, tg.target, inboxview.NudgeText(f.BriefPath, n))
		cancel()
		lock.Release()
		if err != nil {
			if errors.Is(err, errPasteLeft) || errors.Is(err, tmuxdesk.ErrScreenChanged) || errors.Is(err, tmuxdesk.ErrPasteTried) {
				// Text may be in the box: no retry today.
				if errors.Is(err, errPasteLeft) {
					out.left = append(out.left, tg.target.Pane)
				}
				continue
			}
			if closeBoxHeldErr(err) {
				f.Held = inboxview.NudgeWaits + tmuxdesk.HeldByDraft
				_ = ws.HoldLeadNudge(key, now)
				continue
			}
			_ = ws.FailLeadNudge(key, now) // nothing typed: one retry later today
			continue
		}
		if err := ws.RecordLeadNudge(key, now, f.BriefMod); err == nil {
			f.Nudge.At, f.Nudge.BriefMod = now, f.BriefMod
		}
		out.typed = append(out.typed, tg.target.Pane)
		out.events = append(out.events, projectLine{f.ProjectID, "Arbor nudged " + common.Quoted(f.Name) + " to update its brief (" + common.Plural(n, "day") + " old)"})
	}
	return out
}

// handleLeadKeep takes a read in: the facts for the flags, a log line per
// nudge, and the one notice about a paste left in a box.
func (m *Model) handleLeadKeep(msg leadKeepMsg) {
	k := &m.leadKeep
	k.busy, k.facts = false, msg.facts
	for _, e := range msg.events {
		_ = m.logLine(e)
		m.notice = common.CleanLine(e.text, 200)
	}
	if k.saidLeft == nil {
		k.saidLeft = map[string]bool{}
	}
	for _, pane := range msg.typed {
		delete(k.saidLeft, pane)
	}
	for _, pane := range msg.left {
		if !k.saidLeft[pane] {
			k.saidLeft[pane] = true
			m.notice = "Arbor's brief nudge was left in a lead's input box without Enter; Arbor types nothing more there until the box is empty"
		}
	}
}

// leadFlags are the leads' flags from the last read, for the inbox. It reads
// no file: it runs on every draw.
func (m *Model) leadFlags() []inboxview.Item {
	days := m.keys.settings.LeadBriefStaleAfter()
	return inboxview.LeadFlags(m.leadKeep.facts, days, m.oneNow())
}
