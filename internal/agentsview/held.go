package agentsview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Held messages: writing to an agent while it works.
//
// The idea in plain words: r on a working agent opens the same reply box,
// and Enter holds the message instead of typing it. Arbor keeps it in
// held.json in its home (workspace/held.go) and types it in when the agent
// next sits at rest at its plain input line, through the same path as a
// reply you send yourself (tmuxdesk.ReplyMessage): the box must be empty
// before the paste, the screen is looked at again before Enter, and one
// Arbor window types at a time. One held message per agent; r on that agent
// opens it again to change it, and emptying it (or Ctrl+X) drops it.
//
// Never surprising: a held message is not sent while the agent asks a
// question or shows a menu, nor while your cursor is in the agent's pane (the
// active pane of an attached tmux client), nor once it is older than
// heldMaxAge (it waits for r, Enter), nor to an agent that was restarted,
// went to another conversation or is gone since it was written (it is kept
// as a draft r brings back). A try refused with nothing typed (text in the
// agent's box, another window typing) is tried again only once the agent's
// screen has changed, and not sooner than heldRetryGap.
//
// Exactly once: every held message has an id and a state. The sender takes
// the typing lock every Arbor window takes before it types, reads held.json
// again and marks the message "sending" by this window BEFORE the paste; only
// a message still "held" can be taken. A send removes it. A refusal that came
// before the paste puts it back, but only when it is the same message still
// marked by this window: a drop or an edit meanwhile wins. Once the paste was
// tried, anything short of a send leaves it as an unsent draft that may be in
// the agent's box, and Arbor never sends it again by itself; one found
// "sending" for longer than heldStaleAfter (its window died mid-send) becomes
// the same draft.

// heldMaxAge is how old a held message may be and still be sent.
const heldMaxAge = 24 * time.Hour

// heldRetryGap is the least time between two tries of one message from one
// window.
const heldRetryGap = 5 * time.Second

// heldSendBudget is the longest one send may take once the message is
// marked as being sent (the budget starts at the mark, so it bounds the
// checks before the paste too); past it the send is cut short.
const heldSendBudget = 60 * time.Second

// heldStaleAfter is how long after its last stamp a message may stay marked
// "sending". A live sender stamps it when it marks it and again right before
// the paste; after a stamp it can still spend at most the rest of
// heldSendBudget (60 s), the paste buffer's cleanup (2 s, a context of its
// own) and the result's write (held.lock waits up to 2 s, written once more
// after a pause when it fails): about 66 s. Two minutes leaves a margin. A
// stamp older than that, or more than heldClockSlack later than now, means the
// window that took it died mid-send (or a clock moved).
const heldStaleAfter = 2 * time.Minute

// heldStale reports whether a message marked "sending" at stamp is stale at
// now.
func heldStale(stamp, now time.Time) bool {
	return stamp.After(now.Add(heldClockSlack)) || now.Sub(stamp) > heldStaleAfter
}

const heldClockSlack = 5 * time.Second

// heldMaybeSent is what is known of a message whose paste was tried but did
// not end in a send.
func heldMaybeSent(name string) string {
	return "may already have been sent, or may be in " + name + "'s input box: look at " + name + " before sending it again"
}

var heldWhys = []struct {
	why string
	err error
}{
	{waitsInBox(tmuxdesk.ErrStoppedInBox), tmuxdesk.ErrStoppedInBox},
	{waitsInBox(tmuxdesk.ErrPaneInMode), tmuxdesk.ErrPaneInMode},
	{"the agent was stopped as it was pasted; it is on the shell's prompt", tmuxdesk.ErrStoppedAtShell},
	{"the agent was stopped as it was pasted; the shell may have it", tmuxdesk.ErrStoppedWhileTyping},
	{"the agent ended as it was pasted; it is on the shell's prompt", tmuxdesk.ErrTypedAtShell},
	{"the agent ended as it was pasted; the shell may have it", tmuxdesk.ErrEndedWhilePasting},
	{"Arbor could not tell whether the agent still ran after the paste", tmuxdesk.ErrPasteUnknown},
}

func waitsInBox(err error) string {
	why, _ := tmuxdesk.WhyInBox("the agent", err)
	return why + "; it waits in the input box"
}

func heldWhy(err error) string {
	for _, w := range heldWhys {
		if errors.Is(err, w.err) {
			return w.why
		}
	}
	return ""
}

func heldWhyErr(why string) error {
	for _, w := range heldWhys {
		if why == w.why {
			return w.err
		}
	}
	return nil
}

func heldNotSent(name string, err error) string {
	switch {
	case errors.Is(err, tmuxdesk.ErrStoppedInBox), errors.Is(err, tmuxdesk.ErrPaneInMode):
		return leftInBoxSays(name, err)
	case errors.Is(err, tmuxdesk.ErrTypedAtShell):
		return "went onto the shell's prompt in " + name + "'s pane, not to the agent, which " + howItLeft(err) + " as it was pasted: clear that line in " + name + "'s pane before pressing Enter there"
	case errors.Is(err, tmuxdesk.ErrEndedWhilePasting):
		return "may be with the shell in " + name + "'s pane, since the agent " + howItLeft(err) + " as it was pasted: look at " + name + "'s pane and clear its prompt line before pressing Enter there"
	case errors.Is(err, tmuxdesk.ErrPasteUnknown):
		return "may be in " + name + "'s input box or on the shell's line in its pane (Arbor could not tell whether the agent still runs): look at " + name + "'s pane before pressing Enter there"
	}
	return heldMaybeSent(name)
}

// heldInterrupted is the Why of a draft whose sender died mid-send.
const heldInterrupted = "Arbor was interrupted while sending this"

// errHeldTakenOver refuses a paste whose "sending" mark is not this
// window's any more (dropped, changed or marked interrupted meanwhile).
var errHeldTakenOver = errors.New("the held message was dropped, changed or taken over meanwhile")

// heldStampError is a failed stamp right before the paste: nothing typed.
type heldStampError struct{ err error }

func (e heldStampError) Error() string {
	return "could not mark the held message as being sent: " + e.err.Error()
}

// heldLockWait is how long a send waits for another window's typing before
// it leaves the message for the next poll.
var heldLockWait = time.Second

// heldState is what this window knows about the held messages.
type heldState struct {
	All      map[string]workspace.HeldMessage // as read last, by workspace.HeldKey
	Mail     []workspace.MailMessage
	Passes   map[string][]workspace.Delivered
	Problem  string // why the file was refused, "" when it was not
	reading  bool   // a read of the file is under way
	sending  string // the key of the message being tried now
	dropping bool
	swept    time.Time
	wait     map[string]string    // why a message waits, by key (its row's line)
	told     map[string]string    // the last notice about a message, by key: each is said once
	tried    map[string]time.Time // when this window last tried a message, by key
	missing  map[string]int       // the poll count when a message's agent was first not listed, by key
	self     string               // this window's id, in a message it is sending
	mine     map[string]bool
	saves    []*heldSave
	unsure   map[string]time.Time
	// active is where the person types (tmuxdesk ActivePanes); a test
	// stands in for it.
	active func(ctx context.Context) (map[string]bool, error)
}

// heldTaken runs between taking a message out of the file and typing it (a
// test looks at the file there).
var heldTaken = func() {}

// heldStamped runs right after the stamp before the paste (a test looks at
// the file there).
var heldStamped = func() {}

type heldKind int

const (
	heldRead    heldKind = iota // the file was read
	heldTried                   // a try to send ended
	heldSaved                   // r, Enter held a message
	heldDropped                 // r, emptied (or Ctrl+X) dropped one
	heldStopped                 // a message was kept back as a draft
	heldMailMoved
	heldPassed
)

// heldMsg is the result of every held-message command.
type heldMsg struct {
	kind    heldKind
	all     map[string]workspace.HeldMessage
	mail    []workspace.MailMessage
	problem string
	key     string
	name    string // the agent's name for a notice
	agent   string // its tmux session
	err     error
	// a try: sent, left in the agent's box, refused with nothing typed (why),
	// waiting (why, for the row's line), or gone from the file meanwhile.
	sent, leftInBox, gone bool
	tried                 error
	refused, wait         string
	// changed: the message was dropped or changed while it was being sent
	// (the person's change won); replaced: a new one is held instead.
	changed, replaced bool
	// afterAll: sent, although another window had marked it interrupted.
	afterAll bool
	// keptDraft: changed while sent, and the changed text was made a draft.
	keptDraft bool
	// clash: a new hold found another window's held message (clashID)
	// meanwhile and was not saved; who, project and conv reopen the box.
	clash         bool
	clashID       string
	who           answerTarget
	project, conv string
	// pruned is how many old held messages the file dropped (workspace
	// ChangeHeld); note is what to say after a change of the file.
	pruned int
	note   string
	// a save: the text (given back when it can't be saved), and whether the
	// message it replaced was gone meanwhile.
	text    string
	program string
	id      string
	from    string
	filed   string
	untold  string
	owed    string
	pass    workspace.Delivered
	passIn  string
	passes  map[string][]workspace.Delivered
	save    *heldSave
}

// heldTick is what a poll adds: read the file again, then maybe send one.
func (m *State) heldTick() tea.Cmd {
	ws := m.host.Workspace()
	h := &m.agents.Answer.Held
	if ws == nil || h.reading || h.sending != "" {
		return nil
	}
	h.reading = true
	projects := m.passProjects()
	desk, ctx := m.desk, m.agents.Ctx
	var aims []tellAim
	if desk != nil && !m.agents.Stopped {
		aims = m.tellAims()
	}
	return func() tea.Msg {
		all, mail, problem := ws.LoadHeldMail()
		if problem == "" && m.tellMissed(ctx, desk, ws, aims, all, mail) {
			all, mail, problem = ws.LoadHeldMail()
		}
		return heldMsg{kind: heldRead, all: all, mail: mail, problem: problem, passes: readPasses(ws, projects)}
	}
}

// handleHeld takes every heldMsg.
func (m *State) handleHeld(msg heldMsg) tea.Cmd {
	h := &m.agents.Answer.Held
	if h.wait == nil {
		h.wait, h.told, h.tried, h.missing = map[string]string{}, map[string]string{}, map[string]time.Time{}, map[string]int{}
	}
	if h.mine == nil {
		h.mine = map[string]bool{}
	}
	cmd := m.handleHeldKind(msg)
	if record := m.recordPass(msg); record != nil {
		cmd = tea.Batch(cmd, record)
	}
	if msg.pruned > 0 { // never silent: said once, and logged
		note := fmt.Sprintf("%d old held messages were dropped", msg.pruned)
		if msg.pruned == 1 {
			note = "1 old held message was dropped"
		}
		m.host.SetNotice(note)
		m.logAnswer(msg.agent, strings.ToLower(note[:1])+note[1:])
	}
	return cmd
}

func (m *State) handleHeldKind(msg heldMsg) tea.Cmd {
	h := &m.agents.Answer.Held
	name := common.CleanLine(firstText(msg.name, msg.agent), common.MaxTitleRunes)
	switch msg.kind {
	case heldRead:
		h.reading = false
		h.All, h.Mail = msg.all, msg.mail
		m.takePasses(msg.passes)
		if msg.problem != "" && msg.problem != h.Problem {
			m.host.SetNotice(common.CleanLine(msg.problem, 200))
		}
		h.Problem = msg.problem
		return m.heldNext()
	case heldTried:
		h.sending = ""
		delete(h.wait, msg.key)
		switch {
		case (msg.sent || msg.leftInBox) && msg.err != nil:
			delete(h.told, msg.key)
			note := "Sent the held message to " + name
			if !msg.sent {
				note = "The held message for " + name + " " + heldNotSent(name, msg.tried)
			}
			m.host.SetNotice(note + ", but Arbor could not write that down (" + common.CleanLine(msg.err.Error(), 80) + "): a change made to it meanwhile may still be held and sent too; r on " + name + " to look")
			m.logAnswer(msg.agent, "could not record the send of the held message to "+name)
			return tea.Batch(m.pollNow(), m.fetchPreview(), m.heldTick())
		case msg.sent && msg.changed:
			delete(h.told, msg.key)
			note := "The earlier held message was already sent to " + name
			if msg.keptDraft {
				note = "The earlier text was already sent to " + name + "; your changed text is kept (r to look at it and send it too)"
			}
			m.host.SetNotice(note)
			m.logAnswer(msg.agent, "sent the held message to "+name)
			return tea.Batch(m.pollNow(), m.fetchPreview(), m.heldTick())
		case msg.sent:
			delete(h.told, msg.key)
			note := "Sent the held message to " + name
			if msg.afterAll {
				note += " after all (it had been marked as interrupted)"
			}
			m.host.SetNotice(note)
			m.logAnswer(msg.agent, "sent the held message to "+name) // never the text
			return tea.Batch(m.pollNow(), m.fetchPreview(), m.heldTick())
		case msg.leftInBox:
			delete(h.told, msg.key)
			if msg.keptDraft {
				m.host.SetNotice("The earlier text " + heldNotSent(name, msg.tried) + "; your changed text is kept (r to look at it and send it too)")
			} else if msg.changed {
				m.host.SetNotice("The earlier held message " + heldNotSent(name, msg.tried))
			} else {
				m.host.SetNotice("The held message for " + name + " " + heldNotSent(name, msg.tried) + ". Arbor won't send it again by itself")
			}
			return tea.Batch(m.pollNow(), m.fetchPreview(), m.heldTick())
		case msg.changed:
			return m.heldTick() // refused, and dropped or changed meanwhile: nothing comes back
		case msg.refused != "":
			h.wait[msg.key] = "waiting: " + msg.refused
			m.tellHeld(msg.key, "The held message for "+name+" waits: "+msg.refused+"; it is tried again once the screen changes")
			return m.heldTick()
		case msg.err != nil:
			m.tellHeld(msg.key, "Could not send the held message to "+name+": "+common.CleanLine(msg.err.Error(), 100))
		case msg.wait != "":
			h.wait[msg.key] = msg.wait
			if msg.note != "" {
				m.tellHeld(msg.key, msg.note)
			}
		}
		return m.heldTick()
	case heldSaved:
		switch {
		case msg.err != nil:
			m.keepHeldText(msg, "Could not hold the message: "+common.CleanLine(msg.err.Error(), 100))
		case msg.clash:
			m.holdClash(msg, name)
		case msg.gone:
			m.keepHeldText(msg, "The held message for "+name+" was sent, dropped or changed meanwhile, so nothing is held")
		default:
			delete(h.told, msg.key)
			h.mine[msg.id] = true
			m.host.SetNotice("Held for " + name + ": it is sent when " + name + " is at rest")
		}
		return m.heldTick()
	case heldDropped:
		switch {
		case msg.err != nil:
			m.host.SetNotice("Could not drop the held message: " + common.CleanLine(msg.err.Error(), 100))
		case msg.gone:
			m.host.SetNotice("The held message for " + name + " was changed in another window; nothing dropped")
		default:
			m.host.SetNotice("Nothing held for " + name)
		}
		return m.heldTick()
	case heldMailMoved:
		return m.handleMailMoved(msg)
	case heldPassed:
		m.takePasses(msg.passes)
		return nil
	case heldStopped:
		h.sending = ""
		if msg.err != nil {
			m.tellHeld(msg.key, "Could not keep back the held message for "+name+": "+common.CleanLine(msg.err.Error(), 100))
			return nil
		}
		if msg.note != "" {
			m.tellHeld(msg.key, msg.note)
		}
		return m.heldTick()
	}
	return nil
}

// holdClash is a new hold that found another window's held message for the
// agent: nothing saved; the box opens again with the text (when the agent is
// still under the cursor and no box is open), and Enter again replaces the
// other one.
func (m *State) holdClash(msg heldMsg, name string) {
	a := &m.agents.Answer
	who := heldClashWho(m.agents.Answer.Held.mine[msg.clashID])
	note := who + " held a message for " + name + " meanwhile; Enter again replaces it"
	if a.Reply.Open || !m.boxAgentUnderCursor(msg.who, "") {
		m.keepHeldText(msg, who+" held a message for "+name+" meanwhile, so yours was not held")
		return
	}
	a.Reply = replyBox{Open: true, Limit: replyLimit(msg.who.Program, true), Who: msg.who, Hold: holdNew, HoldProject: msg.project, HoldConv: msg.conv, HoldID: msg.clashID}
	a.Reply.Input.ready()
	a.Reply.Input.SetValue(msg.text)
	m.host.SetNotice(note)
}

func heldClashWho(mine bool) string {
	if mine {
		return "This window already"
	}
	return "Another window"
}

// tellHeld says note about the message with this key, unless it was the
// last thing said about it.
func (m *State) tellHeld(key, note string) {
	h := &m.agents.Answer.Held
	if h.told[key] == note {
		return
	}
	h.told[key] = note
	m.host.SetNotice(note)
}

// keepHeldText keeps the text of a hold that was not written, for r.
func (m *State) keepHeldText(msg heldMsg, why string) {
	if msg.text == "" {
		m.host.SetNotice(why)
		return
	}
	k := &keptReply{Who: answerTarget{Name: msg.agent, Program: msg.program, Shown: msg.name}, Text: msg.text, Owed: msg.owed}
	m.agents.Answer.keep(k)
	m.host.SetNotice(why + ". " + m.keptSays(k))
}

// heldNext picks the one held message to try now, if any: the oldest whose
// agent is the same as when it was written and that the poll does not show
// working. A message of yours whose agent changed is kept back as a draft
// instead (another agent's goes to a file, and its sender is told), one
// found "sending" too long becomes an unsent draft, and a draft kept back
// because its agent was not listed goes back to held when the same agent is
// listed again.
func (m *State) heldNext() tea.Cmd {
	a := &m.agents
	h := &a.Answer.Held
	if !a.Polled && a.Polls == 0 || a.Stopped || h.sending != "" || m.desk == nil || len(h.All) == 0 && len(h.Mail) == 0 {
		return nil
	}
	keys := make([]string, 0, len(h.All))
	for k := range h.All {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return h.All[keys[i]].At.Before(h.All[keys[j]].At) })
	now := m.now()
	for _, key := range keys {
		e := h.All[key]
		name := common.CleanLine(firstText(e.Shown, e.Agent), common.MaxTitleRunes)
		if why := m.listUnread(e.Program); why != "" && e.State != workspace.HeldSending {
			if e.State == workspace.HeldWaiting && !m.heldDraft(e) {
				if _, _, _, missing, _ := m.heldAgent(e); missing { // no row to say it on
					m.tellHeld(key, "The held message for "+name+" waits: "+why)
				}
			}
			continue
		}
		stands, own := m.heldStands(e)
		if why := m.heldLost(key, e, stands); why != "" {
			return m.giveUpHeld(key, e, why)
		}
		if m.stepsAside(key, e) {
			return m.stepAside(key, e)
		}
		switch {
		case e.State == workspace.HeldSending:
			if heldStale(e.SendingAt, now) {
				// Taken by one window only: the mark is read again under the
				// lock, by id and stamp, and must still be stale.
				clock := m.now
				return m.fixHeld(key, e, heldInterrupted+" (the held message to "+name+"): it "+heldMaybeSent(name), func(cur *workspace.HeldMessage) bool {
					if cur.State != workspace.HeldSending || !cur.SendingAt.Equal(e.SendingAt) || !heldStale(cur.SendingAt, clock()) {
						return false
					}
					cur.State, cur.Sender, cur.SendingAt = workspace.HeldInBox, "", time.Time{}
					cur.Why = heldInterrupted
					return true
				})
			}
			continue
		case e.State == workspace.HeldInBox:
			continue // never sent again by itself, nor held again
		case e.Stopped != "":
			if !e.Gone {
				if projectMessage(m.host.Workspace(), e.Project, e.From, e.Agent, e.Text) {
					return m.fixHeld(key, e, "", func(cur *workspace.HeldMessage) bool { return cur.Stopped != "" && !cur.Gone })
				}
				continue // final: r, Enter holds it again
			}
			if last, ok := h.tried[key]; ok && now.Sub(last) < heldRetryGap {
				continue
			}
			// Not listed when it was kept back: held again when the same
			// agent is listed again; kept back for good when it is listed
			// but not the same (or not running).
			t, row, gone, missing, live := m.heldAgent(e)
			if !live || missing {
				continue
			}
			if gone != "" && (stands == standsSame || stands == standsUnread) {
				continue
			}
			why := gone
			if why == "" {
				why = heldChanged(m.followHeld(e, row), t, row)
			}
			if why != "" && stands == standsUnread {
				continue
			}
			if why != "" && stands == standsSame {
				if own.TmuxPane == t.Pane.PaneID {
					h.sending, h.tried[key] = key, now
					return m.carryHeld(key, e, t, row, own.TmuxPID)
				}
				if !m.mailSettled(e.ID) {
					continue
				}
			}
			if why == "" {
				return m.fixHeld(key, e, name+" is listed again; its held message is held again", func(cur *workspace.HeldMessage) bool {
					if cur.State != workspace.HeldWaiting || cur.Stopped != e.Stopped || !cur.Gone {
						return false
					}
					cur.Stopped, cur.Gone = "", false
					return true
				})
			}
			if m.fromAgent(e) {
				if m.heldOpen(key) {
					continue
				}
				return m.stopUnlessUnlisted(key, e, t.Pane.PaneID, m.giveUpHeld(key, e, why))
			}
			return m.stopUnlessUnlisted(key, e, t.Pane.PaneID, m.fixHeld(key, e, "The held message for "+name+" was not sent: "+why+". r on "+name+" brings it back", func(cur *workspace.HeldMessage) bool {
				if cur.State != workspace.HeldWaiting || cur.Stopped != e.Stopped || !cur.Gone {
					return false
				}
				cur.Stopped, cur.Gone = why, false
				return true
			}))
		}
		if now.Sub(e.At) > heldMaxAge {
			if projectMessage(m.host.Workspace(), e.Project, e.From, e.Agent, e.Text) {
				return m.stopHeld(key, e, "the message was older than a day", false)
			}
			m.tellHeld(key, "The held message for "+name+" is older than a day and was not sent; r on "+name+", Enter holds it again")
			continue
		}
		if m.heldOpen(key) {
			continue // being changed in this window's box
		}
		if last, ok := h.tried[key]; ok && now.Sub(last) < heldRetryGap {
			continue
		}
		t, row, gone, missing, live := m.heldAgent(e)
		if !live {
			continue
		}
		if missing { // not listed: gone only when two polls in a row miss it
			first, seen := h.missing[key]
			if !seen {
				h.missing[key] = a.Polls
				continue
			}
			if a.Polls < first+1 {
				continue
			}
		}
		delete(h.missing, key)
		if gone != "" {
			return m.stopUnlessUnlisted(key, e, "", m.stopHeld(key, e, gone, missing || stands == standsSame || stands == standsUnread || m.fromAgent(e)))
		}
		e = m.followHeld(e, row)
		if changed := heldChanged(e, t, row); changed != "" {
			if stands == standsSame && own.TmuxPane == t.Pane.PaneID {
				h.sending, h.tried[key] = key, now
				return m.carryHeld(key, e, t, row, own.TmuxPID)
			}
			if stands == standsUnread || stands == standsSame && !m.mailSettled(e.ID) {
				continue
			}
			if m.fromAgent(e) {
				return m.stopUnlessUnlisted(key, e, t.Pane.PaneID, m.giveUpHeld(key, e, changed))
			}
			return m.stopUnlessUnlisted(key, e, t.Pane.PaneID, m.stopHeld(key, e, changed, false))
		}
		moved := stands == standsSame && own.TmuxPane != t.Pane.PaneID
		if !moved {
			delete(h.unsure, e.ID)
		}
		if m.heldWorking(row) {
			continue
		}
		h.sending, h.tried[key] = key, now
		var again tea.Cmd
		switch {
		case stands == standsUnread || stands == standsSame && !moved:
			again = m.carryHeld(key, e, t, row, own.TmuxPID)
		case moved && !m.mailSettled(e.ID):
			again = func() tea.Msg {
				return heldMsg{kind: heldTried, key: key, name: e.Shown, agent: e.Agent, wait: newStartWait}
			}
		}
		return m.sendHeld(key, e, t, again)
	}
	return m.mailNext()
}

func (m *State) heldOpen(key string) bool {
	box := m.agents.Answer.Reply
	return box.Open && box.Hold != holdNone && workspace.HeldKey(box.HoldProject, box.Who.Name) == key
}

func (m *State) fromAgent(e workspace.HeldMessage) bool {
	return e.From != "" && e.State == workspace.HeldWaiting && !projectMessage(m.host.Workspace(), e.Project, e.From, e.Agent, e.Text)
}

func (m *State) giveUpHeld(key string, e workspace.HeldMessage, why string) tea.Cmd {
	h, ws, now, tell := &m.agents.Answer.Held, m.host.Workspace(), m.now(), m.mailSender(e.Project, e.From, e.Agent, e.At)
	h.sending, h.tried[key] = key, now
	return func() tea.Msg { return fileHeldMail(ws, key, e, why, now, tell) }
}

func (m *State) heldStands(e workspace.HeldMessage) (mailStanding, tree.Process) {
	if !m.fromAgent(e) {
		return standsUnknown, tree.Process{}
	}
	return m.mailStands(e.Project, e.Agent, e.At)
}

func (m *State) heldLost(key string, e workspace.HeldMessage, stands mailStanding) string {
	h, now := &m.agents.Answer.Held, m.now()
	last, tried := h.tried[key]
	if !m.fromAgent(e) || tried && now.Sub(last) < heldRetryGap || m.heldOpen(key) {
		return ""
	}
	if now.Sub(e.At) > heldMaxAge {
		return "it was older than a day"
	}
	_, _, gone, missing, live := m.heldAgent(e)
	if live && (missing || gone != "") && !m.agents.PanesUnread && stands == standsNot && m.mailSettled(e.ID) {
		return mailEnded(e.Agent)
	}
	if stands == standsSame && missing {
		delete(h.unsure, e.ID)
	}
	return ""
}

func (m *State) carryHeld(key string, e workspace.HeldMessage, t answerTarget, row Row, pid int) tea.Cmd {
	desk, ctx, ws := m.desk, m.agents.Ctx, m.host.Workspace()
	delete(m.agents.Answer.Held.unsure, e.ID)
	next := e
	next.Program, next.Pane, next.PID, next.Conversation, next.Process = t.Program, t.Pane.PaneID, t.Pane.PID, "", ""
	if row.Session != nil {
		next.Conversation = row.Session.SessionID
	}
	return func() tea.Msg {
		wait := heldMsg{kind: heldTried, key: key, name: e.Shown, agent: e.Agent, wait: newStartWait}
		if holds, err := desk.PaneHolds(ctx, next.Pane, pid); err != nil || !holds {
			return wait
		}
		if heldByProcess(next.Program) {
			var err error
			if next.Process, err = desk.PaneProcess(ctx, next.Pane); err != nil {
				return wait
			}
		}
		return fixHeldNow(ws, key, e, "", func(cur *workspace.HeldMessage) bool {
			if cur.State != workspace.HeldWaiting || cur.Stopped != e.Stopped {
				return false
			}
			cur.Program, cur.Pane, cur.PID, cur.Conversation, cur.Process = next.Program, next.Pane, next.PID, next.Conversation, next.Process
			cur.Stopped, cur.Gone, cur.Refused, cur.Why = "", false, "", ""
			return true
		})
	}
}

// listUnread says why the list that shows the agents of program could not be
// read, "" when it was: a message to one of them waits, since Arbor can't tell
// that it is still the same agent. Claude Code lists its own agents; those of
// every other program come from tmux's list of panes.
func (m *State) listUnread(program string) string {
	why, _ := m.listUnreadWords(program)
	return why
}

func (m *State) listUnreadWords(program string) (why, short string) {
	a := &m.agents
	k := programs.ByProgram(program)
	switch {
	case !k.IsClaudeCode():
		if a.PanesUnread {
			return "tmux can't list its panes, so " + k.Name + "'s agents can't be seen now", "tmux fails"
		}
	case a.ClaudeUnknown:
		return k.Name + " wasn't found on PATH, so its agents can't be seen", "no " + k.Program
	case a.ClaudeListFailed, a.EmptyPolls > 0:
		return k.Name + "'s agent list can't be read (" + common.CleanLine(a.PollErr, 100) + ")", k.Program + " fails"
	}
	return "", ""
}

// heldAgent finds the agent a message was written for, by its project and
// tmux session, as the last poll shows it. gone is set when the agent is not
// running (missing: it is not listed at all; otherwise its row has no tmux
// pane: paused, closed or ended); live is false when nothing can be said now.
func (m *State) heldAgent(e workspace.HeldMessage) (t answerTarget, row Row, gone string, missing, live bool) {
	name := common.CleanLine(firstText(e.Shown, e.Agent), common.MaxTitleRunes)
	listed := false
	for _, r := range m.agentRowsWith(false) {
		if r.Head || r.Remote != nil || r.TmuxName != e.Agent || r.ProjectID != e.Project {
			continue
		}
		listed = true
		if k := programs.ByRuntime(r.Runtime); r.Session == nil && !k.IsCodex() && !k.IsOpenCode() && !k.IsGrok() && !k.IsMuse() && !k.IsAntigravity() {
			continue
		}
		t, w := m.answerTargetFor(r)
		if w != "" {
			return answerTarget{}, r, "", false, false // can't type into it now (tmux is away, Arbor's own pane): wait
		}
		return t, r, "", false, true
	}
	if !listed {
		return answerTarget{}, Row{}, name + " is not listed", true, true
	}
	return answerTarget{}, Row{}, name + " is not running any more (paused, closed or ended)", false, true
}

// heldChanged says how the agent of t is not the one e was written for, ""
// when it is the same: the program, the pane, and for Claude the process and
// the conversation (which follows /clear and /resume; sendHeld reads it again
// from the session card just before the paste). For Codex and OpenCode the
// run in the pane is compared when it is sent (sendHeld, tmuxdesk
// PaneProcess); they have no conversation id Arbor reads, so a new
// conversation inside the same process is not seen.
func heldChanged(e workspace.HeldMessage, t answerTarget, row Row) string {
	if t.Name == "" {
		return ""
	}
	name := common.CleanLine(firstText(e.Shown, e.Agent), common.MaxTitleRunes)
	conv := ""
	if row.Session != nil {
		conv = row.Session.SessionID
	}
	switch {
	case t.Program != e.Program, t.Pane.PaneID != e.Pane:
		return name + " was restarted since"
	case t.Program == tmuxdesk.ProgramClaude && t.Pane.PID != e.PID:
		return name + " was restarted since"
	case t.Program == tmuxdesk.ProgramClaude && conv != e.Conversation:
		return heldOtherConversation(name)
	}
	return ""
}

// heldByProcess reports whether a held message for an agent of program is
// tied to the run in its pane (tmuxdesk PaneProcess) rather than to a process
// id on its row: Codex, OpenCode, Grok Build, Antigravity and Muse Code, whose rows have none.
func heldByProcess(program string) bool {
	k := programs.ByProgram(program)
	return k.IsCodex() || k.IsOpenCode() || k.IsGrok() || k.IsMuse() || k.IsAntigravity()
}

func heldOtherConversation(name string) string {
	return name + " is in another conversation now (a /clear or a resume)"
}

// heldWorking reports whether the poll shows the agent of row working (its
// screen decides the rest).
func (m *State) heldWorking(row Row) bool {
	if row.Session != nil {
		return row.Session.State == claudecode.StateWorking
	}
	panes := m.agents.CodexPanes
	if programs.ByRuntime(row.Runtime).IsOpenCode() {
		panes = m.agents.OpenCodePanes
	}
	if programs.ByRuntime(row.Runtime).IsGrok() || programs.ByRuntime(row.Runtime).IsMuse() || programs.ByRuntime(row.Runtime).IsAntigravity() {
		panes = m.agents.BasicPanes
	}
	for _, p := range panes {
		if p.Name == row.TmuxName {
			return p.State == CodexWorking
		}
	}
	return false
}

// stopHeld keeps a message back as a draft: it is not sent, and r on its
// agent brings it back. gone: because its agent was not listed; that is not
// final: it goes back to held when the same agent is listed again.
func (m *State) stopHeld(key string, e workspace.HeldMessage, why string, gone bool) tea.Cmd {
	name := common.CleanLine(firstText(e.Shown, e.Agent), common.MaxTitleRunes)
	note := "The held message for " + name + " was not sent: " + why + ". r on " + name + " brings it back"
	if gone {
		note = "The held message for " + name + " waits: " + why + "; held until it is back"
	}
	return m.fixHeld(key, e, note, func(cur *workspace.HeldMessage) bool {
		if cur.State != workspace.HeldWaiting || cur.Stopped != "" {
			return false
		}
		cur.Stopped, cur.Gone = why, gone
		return true
	})
}

// fixHeld changes the message e in the file with change, when it is still
// the same message (by id) and change agrees; note is said when it did.
func (m *State) fixHeld(key string, e workspace.HeldMessage, note string, change func(*workspace.HeldMessage) bool) tea.Cmd {
	ws := m.host.Workspace()
	m.agents.Answer.Held.sending = key
	return func() tea.Msg {
		return fixHeldNow(ws, key, e, note, change)
	}
}

func fixHeldNow(ws *workspace.Workspace, key string, e workspace.HeldMessage, note string, change func(*workspace.HeldMessage) bool) heldMsg {
	did := false
	pruned, err := ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
		cur, ok := all[key]
		if !ok || cur.ID != e.ID || !change(&cur) {
			return
		}
		all[key], did = cur, true
		if cur.Stopped != "" && !cur.Gone && projectMessage(ws, cur.Project, cur.From, cur.Agent, cur.Text) {
			delete(all, key)
			missedTelling(ws, cur.Project, cur.Agent, time.Now())
			note = common.CleanLine(firstText(cur.Shown, cur.Agent), common.MaxTitleRunes) + " was not told about its project (" + cur.Stopped + "): Arbor tells it again"
		}
	})
	res := heldMsg{kind: heldStopped, key: key, name: e.Shown, agent: e.Agent, err: err, pruned: pruned}
	if did {
		res.note = note
	}
	return res
}

// fileHeldMail is fileMail for another agent's message that is held already.
func fileHeldMail(ws *workspace.Workspace, key string, e workspace.HeldMessage, why string, now time.Time, tell func(why, path string) string) heldMsg {
	did := false
	path, err := ws.KeepUndelivered(e.ID, e.From, e.Agent, e.Text, now)
	if err != nil {
		return heldMsg{kind: heldMailMoved, key: key, name: e.Shown, agent: e.Agent, from: e.From, err: err}
	}
	pruned, err := ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
		if cur, ok := all[key]; ok && cur.ID == e.ID && cur.State == workspace.HeldWaiting {
			delete(all, key)
			did = true
		}
	})
	untold := ""
	if did && err == nil {
		untold = tell(why, path)
	}
	return heldMsg{untold: untold, kind: heldMailMoved, key: key, name: e.Shown, agent: e.Agent, from: e.From, refused: why, filed: path, sent: did, err: err, pruned: pruned}
}

// sendHeld tries to send one held message (off the Update loop).
func (m *State) sendHeld(key string, e workspace.HeldMessage, t answerTarget, again tea.Cmd) tea.Cmd {
	desk, ctx, ws := m.desk, m.agents.Ctx, m.host.Workspace()
	h := &m.agents.Answer.Held
	active := h.active
	if active == nil {
		active = desk.ActivePanes
	}
	if h.self == "" {
		h.self = workspace.NewHeldID()
	}
	self := h.self
	cards, _ := m.cardOps()
	now := m.now()
	clock := m.now
	turn := m.lastTurn(e.Project, e.Agent)
	tell, agents := m.mailSender(e.Project, e.From, e.Agent, e.At), m.fromAgent(e)
	return func() tea.Msg {
		res := heldMsg{kind: heldTried, key: key, name: t.shownName(), agent: t.Name}
		name := common.CleanLine(t.shownName(), common.MaxTitleRunes)
		stop := func(why string) tea.Msg {
			if again != nil {
				return again()
			}
			if agents {
				return fileHeldMail(ws, key, e, why, now, tell)
			}
			return fixHeldNow(ws, key, e, "The held message for "+name+" was not sent: "+why+". r on "+name+" brings it back", func(cur *workspace.HeldMessage) bool {
				if cur.State != workspace.HeldWaiting || cur.Stopped != "" {
					return false
				}
				cur.Stopped = why
				return true
			})
		}
		if mail, ours := mailOf(e); ours && ws.OwesFirst(e.Project, e.Agent, mail.Text, turn) {
			res.gone = true
			res.pruned, res.err = ws.ChangeHeldMail(func(all map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) {
				if all[key].ID == e.ID {
					backToMail(all, mail, key)
				}
			})
			return res
		}
		if long := heldTooLong(t.Program, e.Text, e.First); long != nil {
			why := "it is too long (" + long.Sizes() + ")"
			if e.From != "" { // an agent's message: as in mailNext, it goes, so the next one is not kept waiting
				return fileHeldMail(ws, key, e, why, now, tell)
			}
			return stop(why)
		}
		// Codex: the same run as when it was written (a Codex started again in
		// the same pane is another foreground process group).
		if heldByProcess(t.Program) {
			if p, err := desk.PaneProcess(ctx, t.Pane.PaneID); err != nil && (e.First || e.From != "") && !tmuxdesk.PaneGone(err) {
				res.wait = "waiting: Arbor can't tell which process runs in " + name + "'s pane"
				return res
			} else if err != nil {
				return stop("Arbor can't tell whether " + name + " was restarted since")
			} else if p != e.Process {
				return stop(name + " was restarted since")
			}
		}
		// Not while the person's cursor is in the agent's pane.
		panes, err := active(ctx)
		if err != nil {
			res.wait = "waiting: Arbor can't tell whether you are typing in " + name + "'s pane"
			return res
		}
		if panes[t.Pane.PaneID] {
			res.wait = "waiting: you are in " + name + "'s pane"
			return res
		}
		// Not while the pane is in copy mode (Enter would go to the mode).
		if in, err := desk.PaneInMode(ctx, t.Pane.PaneID); err == nil && in {
			res.wait, res.note = heldCopyMode(name)
			return res
		}
		// Only at rest at the plain input line.
		screen, err := desk.CapturePaneByID(ctx, t.Pane.PaneID, 60)
		if err != nil {
			res.wait = "waiting: can't read " + name + "'s screen"
			return res
		}
		switch r, why := tmuxdesk.ReplyReadiness(screen, t.Program); r {
		case tmuxdesk.Ready:
		case tmuxdesk.NotReadyWorking:
			res.wait = "sent when " + name + " is at rest"
			return res
		case tmuxdesk.NotReadyAsking, tmuxdesk.NotReadyMenu, tmuxdesk.NotReadyRefused:
			res.wait = "waiting: " + name + " is asking something; answer it first"
			return res
		default:
			res.wait = "waiting: " + name + " is not at its input line"
			if detail := tmuxdesk.ReadinessDetail(why); detail != "" {
				res.wait += " (" + common.CleanLine(detail, 120) + ")"
			}
			return res
		}
		print := screenPrint(screen)
		if e.Refused == print {
			res.wait = "waiting: " + firstText(e.Why, "it was refused") + "; tried again once the screen changes"
			return res
		}
		// One window types at a time.
		lock, err := ws.TypingLock(heldLockWait)
		if err != nil {
			if workspace.IsTypingBusy(err) {
				res.wait = "waiting: another Arbor window is typing"
				return res
			}
			res.err = err
			return res
		}
		defer lock.Release()
		// Claude's conversation, read again from its session card (the poll's
		// may be a few seconds old): a /clear since stops it.
		if t.Program == tmuxdesk.ProgramClaude && cards != "" {
			if card, err := claudecode.ReadCard(cards, t.Pane.PID); err == nil && (parking{m}).conversation(card) != e.Conversation {
				if agents {
					res.wait = "waiting: Arbor's list doesn't show " + name + "'s new conversation yet"
					return res
				}
				return stop(heldOtherConversation(name))
			}
		}
		if err := ws.SettleFirstKeptAs(e.ID); err != nil {
			res.wait = "waiting: Arbor can't write its start journal (" + common.CleanLine(err.Error(), 80) + ")"
			return res
		}
		// Marked as being sent by this window before anything is typed, stamped
		// with the time of the mark: only a message still held can be taken, so
		// it can't go twice.
		var took workspace.HeldMessage
		found := false
		var sendingAt time.Time
		res.pruned, err = ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
			if cur, ok := all[key]; ok && cur.ID == e.ID && cur.State == workspace.HeldWaiting && cur.Stopped == "" {
				sendingAt = clock().UTC()
				cur.State, cur.Sender, cur.SendingAt = workspace.HeldSending, self, sendingAt
				all[key], took, found = cur, cur, true
			}
		})
		if err != nil {
			res.err = err
			return res
		}
		if !found {
			res.gone = true // sent, changed or dropped meanwhile
			return res
		}
		sctx, cancel := context.WithTimeout(ctx, heldSendBudget) // from the mark
		heldTaken()
		// Right before the paste step, after the reply's own checks: stamped
		// again, and only while the mark is still this window's.
		sctx = tmuxdesk.WithBeforePaste(sctx, func() error {
			stamp := clock().UTC()
			ours := false
			n, err := ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
				cur, ok := all[key]
				if ok && cur.ID == took.ID && cur.State == workspace.HeldSending && cur.Sender == self && cur.SendingAt.Equal(sendingAt) {
					cur.SendingAt = stamp
					all[key], ours = cur, true
				}
			})
			res.pruned += n
			switch {
			case err != nil:
				return heldStampError{err}
			case !ours:
				return errHeldTakenOver
			}
			sendingAt = stamp
			heldStamped()
			return nil
		})
		if took.First && programs.ByProgram(t.Program).FirstPrompt == programs.PromptTyped {
			err = desk.TypeFirstMessage(sctx, t.Pane, took.Text)
		} else {
			_, err = desk.ReplyMessage(sctx, t.Pane, t.Program, took.Text)
		}
		cancel()
		// The end of the send, in the file. Only the same message (by id) is
		// touched: one dropped or changed meanwhile stays as the person left it.
		// One another window marked interrupted meanwhile (it can only have
		// been this send) is settled by what this send knows.
		var change func(cur workspace.HeldMessage, all map[string]workspace.HeldMessage)
		switch {
		case err == nil:
			res.sent = true
			if took.From != "" {
				res.pass, res.passIn = workspace.Delivered{ID: took.ID, From: took.From, To: took.Agent, At: clock().UTC()}, took.Project
			}
			change = func(cur workspace.HeldMessage, all map[string]workspace.HeldMessage) {
				res.afterAll = cur.State == workspace.HeldInBox
				delete(all, key)
			}
		case errors.Is(err, tmuxdesk.ErrPasteTried):
			res.leftInBox, res.tried = true, err // it may be in the box, or sent: never sent again by itself
			change = func(cur workspace.HeldMessage, all map[string]workspace.HeldMessage) {
				cur.State, cur.Sender, cur.SendingAt, cur.Why = workspace.HeldInBox, "", time.Time{}, heldWhy(err)
				all[key] = cur
			}
		default: // nothing was typed: held again, as it was
			back := func(cur *workspace.HeldMessage) {}
			var stampErr heldStampError
			switch {
			case errors.Is(err, tmuxdesk.ErrStoppedInFront):
				res.wait = "waiting: " + name + " is stopped and reads nothing until it is continued"
			case errors.Is(err, tmuxdesk.ErrOtherInFront):
				res.wait = "waiting: the program in front in " + name + "'s pane is not the agent Arbor has on record"
			case errors.Is(err, tmuxdesk.ErrNotAgent) && again != nil:
				res.wait = "waiting: " + name + "'s pane isn't running the agent now"
			case errors.Is(err, tmuxdesk.ErrNotAgent):
				back = func(cur *workspace.HeldMessage) {
					cur.Stopped, cur.Gone = name+"'s pane isn't running the agent any more", agents
				}
			case errors.Is(err, tmuxdesk.ErrPaneInMode):
				res.wait, res.note = heldCopyMode(name)
			case errors.Is(err, context.Canceled), errors.As(err, &stampErr):
				res.err = err
			case errors.Is(err, tmuxdesk.ErrAgentNotTold):
				res.wait = "waiting: Arbor can't tell which process in " + name + "'s pane is the agent"
			case errors.Is(err, errHeldTakenOver), errors.Is(err, tmuxdesk.ErrProcessUnread):
			default:
				res.refused = heldRefusal(err)
				back = func(cur *workspace.HeldMessage) {
					cur.Refused, cur.RefusedAt, cur.Why = print, now.UTC(), res.refused
				}
			}
			change = func(cur workspace.HeldMessage, all map[string]workspace.HeldMessage) {
				mine := cur.State == workspace.HeldSending && cur.Sender == self && cur.SendingAt.Equal(sendingAt)
				if !mine && cur.State != workspace.HeldInBox {
					res.changed = true
					return
				}
				cur.State, cur.Sender, cur.SendingAt, cur.Why = workspace.HeldWaiting, "", time.Time{}, ""
				back(&cur)
				all[key] = cur
			}
		}
		write := func() (int, error) {
			res.changed, res.replaced, res.keptDraft, res.afterAll = false, false, false, false
			return ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
				cur, ok := all[key]
				if !ok || cur.ID != took.ID {
					res.changed, res.replaced = true, ok
					// Changed while this send was under way, and the earlier text
					// went (or may have): the changed text is not held; it is a
					// draft until r, Enter, so the agent never gets both by itself.
					if ok && (res.sent || res.leftInBox) && cur.State == workspace.HeldWaiting && cur.Stopped == "" {
						cur.Stopped = "the earlier text " + heldNotSent(name, res.tried)
						if res.sent {
							cur.Stopped = "the earlier text was already sent to " + name
						}
						all[key], res.keptDraft = cur, true
					}
					return
				}
				change(cur, all)
			})
		}
		if res.sent && tellsProject(ws, took.Project, took.Agent, took.Text) {
			ws.ToldArrived(took.Project, took.Agent)
		}
		n, perr := write()
		if perr != nil { // once more after a pause
			time.Sleep(200 * time.Millisecond)
			n, perr = write()
		}
		res.pruned += n
		if res.sent && took.First {
			m.firstArrived(took)
		}
		if perr != nil {
			res.err = perr // still marked sending: it becomes an unsent draft later, never sent twice
			res.changed, res.replaced, res.keptDraft, res.afterAll = false, false, false, false
		}
		if res.changed && !res.sent && !res.leftInBox {
			res.refused, res.wait, res.err = "", "", nil
		}
		return res
	}
}

// heldCopyMode is the row's line and the notice while the agent's pane is
// in copy mode.
func heldCopyMode(name string) (wait, note string) {
	return "waiting: pane in copy mode (press q there)", "The held message for " + name + " waits: " + name + "'s pane is in copy mode (press q there)"
}

// heldRefusal is why a held message was not typed, in words.
func heldRefusal(err error) string {
	var box tmuxdesk.NotAtBoxError
	switch {
	case errors.As(err, &box):
		return box.Why
	case errors.Is(err, tmuxdesk.ErrBoxHoldsPaste):
		return "the agent's input box holds a pasted text"
	case errors.Is(err, tmuxdesk.ErrBoxNotEmpty):
		return "the agent's input box holds text"
	case errors.Is(err, tmuxdesk.ErrScreenChanged):
		return "the agent's screen changed"
	case errors.Is(err, tmuxdesk.ErrAgentView):
		return "the agent's pane shows Claude Code's list of agents, not the conversation"
	case errors.Is(err, tmuxdesk.ErrOtherOnPane):
		return "Arbor can't tell that the agent's pane shows its conversation"
	}
	return common.CleanLine(err.Error(), 100)
}

func heldTooLong(program, text string, first bool) *tmuxdesk.TooLongError {
	if first && programs.ByProgram(program).FirstPrompt == programs.PromptTyped {
		return tmuxdesk.FirstMessageTooLong(program, text)
	}
	return tmuxdesk.TooLong(program, text)
}

// screenPrint is a short fingerprint of a screen.
func screenPrint(screen string) string {
	sum := sha256.Sum256([]byte(screen))
	return hex.EncodeToString(sum[:12])
}

// ---- r on an agent ----

// holdMode is what the reply box does on Enter: send (holdNone), hold a new
// message (holdNew), or change the held one (holdEdit).
type holdMode int

const (
	holdNone holdMode = iota
	holdNew
	holdEdit
)

// heldFor is the held message of the agent in tmux session name of
// project, if any.
func (m *State) heldFor(project, name string) (string, workspace.HeldMessage, bool) {
	key := workspace.HeldKey(project, name)
	e, ok := m.agents.Answer.Held.All[key]
	return key, e, ok
}

// openHold opens the reply box to hold a message for the agent of t (the
// row under the cursor): with the held one's text, the cursor at its end,
// when there is one.
func (m *State) openHold(t answerTarget, row Row, mode holdMode) {
	limit := replyLimit(t.Program, true)
	box := replyBox{Open: true, Limit: limit, Who: t, Hold: mode, HoldProject: row.ProjectID}
	if row.Session != nil {
		box.HoldConv = row.Session.SessionID
	}
	m.agents.Answer.Reply = box
	m.agents.Answer.Reply.Input.ready()
	if mode == holdEdit {
		box := &m.agents.Answer.Reply
		_, e, held := m.heldFor(row.ProjectID, t.Name)
		if held {
			box.HoldID, box.HoldNote = e.ID, m.heldStatus(e)
			if e.From != "" {
				box.HoldNote = "a message from " + common.CleanLine(e.From, common.MaxTitleRunes) + " (arbor send), not yours; " + box.HoldNote
			}
		} else if n, owed := m.owedFirst(row); owed {
			box.HoldOwed, box.HoldNote, e.Text, e.First = &n, m.owedNote(row, n.First), n.First.Text, true
			box.HoldCut, e.Edited = m.longPromptFile(row, n.First), n.First.Edited
			if k := m.agents.Answer.takeKept(func(k *keptReply) bool { return k.Owed == n.Token }); k != nil {
				e.Edited = e.Edited || strings.TrimSpace(k.Text) != strings.TrimSpace(e.Text)
				e.Text = k.Text
			}
		}
		if e.First && programs.ByProgram(t.Program).FirstPrompt == programs.PromptTyped {
			box.HoldFirst, box.Limit = true, tmuxdesk.MaxSendBytes
		}
		box.Input.SetValue(e.Text)
		box.HoldEdited, box.HoldOpened = e.Edited, strings.TrimSpace(box.Input.Value())
		if held || box.HoldOwed != nil && e.Text == box.HoldOwed.First.Text {
			box.HoldWas = box.Input.Value()
		}
		return
	}
	m.bringBack(t, "", "")
}

// holdKey takes Enter, Esc and Ctrl+X while the box holds a message. The
// bool is false for any other key.
func (m *State) holdKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	box := &m.agents.Answer.Reply
	name := common.CleanLine(box.Who.shownName(), common.MaxTitleRunes)
	switch msg.String() {
	case "esc":
		typed := strings.TrimSpace(box.Input.Value()) != ""
		mode, owed, more := box.Hold, box.HoldOwed, m.moreKept(box.Who, "", "")
		m.closeReply()
		switch {
		case owed != nil:
			m.host.SetNotice("The first message for " + name + " is not sent; r opens it again")
		case mode == holdEdit:
			m.host.SetNotice("The held message for " + name + " is unchanged")
		case typed:
			m.host.SetNotice("Nothing held" + more)
		}
		return nil, true
	case "ctrl+x":
		if box.Hold != holdEdit {
			return nil, false
		}
		return m.dropBoxed(), true
	case "enter":
		text := strings.TrimSpace(box.Input.Value())
		if text == "" {
			if box.Hold == holdEdit {
				return m.dropBoxed(), true
			}
			m.closeReply()
			m.host.SetNotice("Nothing held: the box was empty")
			return nil, true
		}
		if why := tmuxdesk.ReplyPrefixProblem(text); why != "" && !box.HoldFirst {
			m.host.SetNotice("The message " + why) // the box stays open to edit it
			return nil, true
		}
		if why := tmuxdesk.GrokReplyProblem(text); programs.ByProgram(box.Who.Program).IsGrok() && why != "" {
			m.host.SetNotice("The message " + why)
			return nil, true
		}
		if why := tmuxdesk.OpenCodeReplyProblem(text); programs.ByProgram(box.Who.Program).IsOpenCode() && why != "" {
			m.host.SetNotice("The message " + why)
			return nil, true
		}
		if long := heldTooLong(box.Who.Program, text, box.HoldFirst); long != nil {
			m.host.SetNotice("Not held: " + tooLongSays(long, box.Who.shownName()))
			return nil, true
		}
		e := workspace.HeldMessage{
			ID: workspace.NewHeldID(), State: workspace.HeldWaiting,
			Project: box.HoldProject, Agent: box.Who.Name, Shown: box.Who.Shown, Program: box.Who.Program,
			Pane: box.Who.Pane.PaneID, PID: box.Who.Pane.PID, Conversation: box.HoldConv,
			Text: text, At: m.now().UTC(), First: box.HoldFirst,
			Edited: box.HoldFirst && (box.HoldEdited || text != box.HoldOpened),
		}
		edit, was, who, owed := box.Hold == holdEdit, box.HoldID, box.Who, box.HoldOwed
		m.closeReply()
		if owed != nil {
			return m.saveOwed(e, owed, who), true
		}
		return m.saveHeld(e, edit, was, who), true
	}
	return nil, false
}

func (m *State) dropBoxed() tea.Cmd {
	box := m.agents.Answer.Reply
	m.closeReply()
	if n, ws := box.HoldOwed, m.host.Workspace(); n != nil {
		return func() tea.Msg {
			return heldMsg{kind: heldDropped, name: box.Who.shownName(), agent: box.Who.Name, err: ws.DropStartNote(n.Token)}
		}
	}
	return m.dropHeld(box.Who, workspace.HeldKey(box.HoldProject, box.Who.Name), box.HoldID)
}

// saveHeld writes a held message, a new one with a new id: it replaces the
// agent's held message, whatever its state (the person's change wins over a
// send under way). A change of a held message (edit) is not written when
// that message is gone or replaced meanwhile (sent, or changed in another
// window): the text is kept for r instead.
//
// A new hold (not edit) does not replace a held message another window wrote
// meanwhile (one that is not was, the id the box was opened with: "" for
// none): nothing is saved, and the box opens again on the text with was set
// to that message, so Enter again replaces it (handleHeld, holdClash).
func (m *State) saveHeld(e workspace.HeldMessage, edit bool, was string, who answerTarget) tea.Cmd {
	ws := m.host.Workspace()
	if ws == nil {
		m.host.SetNotice("Arbor has no home folder, so nothing can be held")
		return nil
	}
	return m.trackSave(e, who, m.writeHeld(ws, e, edit, was, who))
}

func (m *State) writeHeld(ws *workspace.Workspace, e workspace.HeldMessage, edit bool, was string, who answerTarget) func() heldMsg {
	key := workspace.HeldKey(e.Project, e.Agent)
	desk, ctx := m.desk, context.Background()
	if m.agents.Ctx != nil {
		ctx = context.WithoutCancel(m.agents.Ctx)
	}
	return func() heldMsg {
		if heldByProcess(e.Program) { // no process id on its row: what runs in its pane now
			p, err := desk.PaneProcess(ctx, e.Pane)
			if err != nil {
				return heldMsg{kind: heldSaved, key: key, name: e.Shown, agent: e.Agent, err: errors.New("can't read which " + programs.ByProgram(e.Program).Name + " runs in its pane: " + err.Error()), text: e.Text, program: e.Program}
			}
			e.Process = p
		}
		gone, clash, clashID := false, false, ""
		pruned, err := ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
			cur, ok := all[key]
			switch {
			case edit && (!ok || cur.ID != was):
				gone = true
			case !edit && ok && cur.ID != was:
				clash, clashID = true, cur.ID
			default:
				all[key] = e
			}
		})
		return heldMsg{kind: heldSaved, key: key, name: e.Shown, agent: e.Agent, err: err, gone: gone, clash: clash, clashID: clashID,
			who: who, project: e.Project, conv: e.Conversation, text: e.Text, program: e.Program, pruned: pruned, id: e.ID}
	}
}

// dropHeld removes the held message id of the agent of t, whatever its state
// (a send under way finishes on its own and nothing comes back). One changed
// in another window meanwhile (another id) is not dropped.
func (m *State) dropHeld(t answerTarget, key, id string) tea.Cmd {
	ws := m.host.Workspace()
	if ws == nil {
		return nil
	}
	return func() tea.Msg {
		gone := false
		pruned, err := ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
			cur, ok := all[key]
			switch {
			case !ok:
			case cur.ID != id:
				gone = true
			default:
				if tellsProject(ws, cur.Project, cur.Agent, cur.Text) {
					ws.ToldArrived(cur.Project, cur.Agent)
				}
				delete(all, key)
			}
		})
		return heldMsg{kind: heldDropped, key: key, name: t.shownName(), agent: t.Name, err: err, gone: gone, pruned: pruned}
	}
}

// ---- what the list shows ----

// HeldOf says whether the agent of row has a held message, and whether it is
// only a draft (not sent: older than a day, its agent changed, or it may be
// in the agent's box).
func (m *State) HeldOf(row Row) (held, draft bool) {
	row = m.heldRow(row)
	if row.TmuxName == "" || row.Remote != nil || row.Head {
		return false, false
	}
	_, e, ok := m.heldFor(row.ProjectID, row.TmuxName)
	if !ok {
		_, owed := m.owedFirst(row)
		return owed, owed
	}
	return true, m.heldDraft(e)
}

func (m *State) heldRow(row Row) Row {
	if row.TmuxName == "" && IsLookingRow(row) {
		if n := m.rowRecord(row); n != nil {
			row.TmuxName = n.Process.TmuxSession
		}
	}
	return row
}

// heldDraft reports whether e is not to be sent until r, Enter.
func (m *State) heldDraft(e workspace.HeldMessage) bool {
	return onlyByHand(e, m.now())
}

// HeldLine is the row's line about its held message ("" when it has none):
// the mark, the message's first line and what happens to it.
func (m *State) HeldLine(row Row) string {
	if held, _ := m.HeldOf(row); !held {
		return m.behindFirst(m.heldRow(row))
	}
	row = m.heldRow(row)
	key, e, ok := m.heldFor(row.ProjectID, row.TmuxName)
	if n, owed := m.owedFirst(row); !ok && owed {
		if IsLookingRow(row) {
			return ui.HeldMark + " " + owedSays(n.First)
		}
		line := ui.HeldMark + " " + owedSays(n.First) + "; r opens it, and you send it"
		if waits := m.mailBehind(workspace.HeldMessage{Project: row.ProjectID, Agent: row.TmuxName, Text: n.First.Text}); waits > 0 && !m.lastTurnOf(row).After(n.At) {
			line += "; " + waitsBehind(waits)
		}
		return line
	}
	first, _, _ := strings.Cut(e.Text, "\n")
	status := m.heldStatus(e)
	if w := m.agents.Answer.Held.wait[key]; w != "" && !m.heldDraft(e) && e.State == workspace.HeldWaiting && m.listUnread(e.Program) == "" {
		status = w
	}
	if n := m.mailBehind(e); n > 0 && m.heldDraft(e) {
		status += "; " + waitsBehind(n)
	}
	return ui.HeldMark + " " + m.owedToo(row) + "held: " + common.CleanLine(first, 60) + " · " + status
}

func (m *State) owedToo(row Row) string {
	n, owed := m.owedFirst(row)
	if !owed {
		return ""
	}
	says := "first message not in"
	if n.First.Going {
		says = "first message may not be in"
	}
	if !IsLookingRow(row) {
		says += ": r offers it once this one is gone"
	}
	return says + " · "
}

func (m *State) behindFirst(row Row) string {
	if row.TmuxName == "" || row.Remote != nil || row.Head {
		return ""
	}
	for _, g := range m.starts.going {
		if g.Project != row.ProjectID || !workspace.SameAgentName(g.Session, row.TmuxName) {
			continue
		}
		n := m.mailBehind(workspace.HeldMessage{Project: row.ProjectID, Agent: row.TmuxName, Text: g.First.Text})
		if n == 0 {
			continue
		}
		waits := common.Plural(n, "message") + " to it can't go in before that"
		if m.starts.isFirstDone(g.Token) {
			return ui.HeldMark + " its first message went in, but Arbor can't write that in its start journal yet; " + waits
		}
		return ui.HeldMark + " its first message is not in yet; " + waits
	}
	return ""
}

func waitsBehind(n int) string {
	return common.Plural(n, "message") + " to it can't go in before this one is sent or dropped"
}

func (m *State) mailBehind(e workspace.HeldMessage) (n int) {
	for _, mail := range m.agents.Answer.Held.Mail {
		if mail.Project == e.Project && mail.To == e.Agent && mail.Text != e.Text {
			n++
		}
	}
	return n
}

func (m *State) HeldShort(row Row) string {
	line := m.HeldLine(row)
	row = m.heldRow(row)
	_, e, ok := m.heldFor(row.ProjectID, row.TmuxName)
	_, why := m.listUnreadWords(e.Program)
	if line == "" || !ok || m.heldDraft(e) || e.State != workspace.HeldWaiting || why == "" {
		return line
	}
	first, _, _ := strings.Cut(e.Text, "\n")
	return m.owedToo(row) + "waits: " + why + " · " + common.CleanLine(first, 60)
}

// heldStatus says what happens to e, in words.
func (m *State) heldStatus(e workspace.HeldMessage) string {
	name := common.CleanLine(firstText(e.Shown, e.Agent), common.MaxTitleRunes)
	switch {
	case e.State == workspace.HeldSending:
		return "being sent now"
	case e.State == workspace.HeldInBox:
		if err := heldWhyErr(e.Why); err != nil {
			return heldNotSent(name, err)
		}
		if e.Why != "" {
			return e.Why + ": it " + heldMaybeSent(name)
		}
		return heldMaybeSent(name)
	case e.Stopped != "" && e.Gone:
		return e.Stopped + "; held until it is back"
	case e.Stopped != "":
		return "not sent: " + e.Stopped + "; Enter holds it again"
	case m.now().Sub(e.At) > heldMaxAge:
		return "older than a day, so not sent; Enter holds it again"
	}
	if why := m.listUnread(e.Program); why != "" {
		return "waiting: " + why
	}
	return "sent when " + name + " is at rest"
}
