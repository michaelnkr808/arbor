package agentsview

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is answering an agent from the Agents view.
//
// The idea in plain words: an agent in a tmux pane sometimes stops and asks
// "may I run this?". You can answer it here without jumping in. When the
// agent's screen shows one of the two prompts Arbor knows, the right pane
// lists its numbered options and pressing a number presses it for you. `r`
// opens a one-line box and sends what you type as a new message. Arbor never
// types on its own: only on these keys, only into a pane it has identified as
// a Claude Code or Codex agent, and only after looking at the screen once more
// to see it is still what you chose from (tmuxdesk/answer.go has the checks).

// answerState is what answering remembers. All of it is memory only.
type answerState struct {
	Reply replyBox
	// Mode is answer mode (the A key).
	Mode answerMode
	// Busy is true while a key or a reply is being typed, so a second one
	// cannot follow before the first is done.
	Busy bool
	// Gen counts the answers sent. A screen read that began before one is
	// dropped (handlePreview), so an old prompt is never shown as new.
	Gen int
	// Last is the prompt that was answered last, and when.
	Last lastAnswer
}

// lastAnswer remembers an answered prompt, so the same prompt is not answered
// twice by two quick key presses.
type lastAnswer struct {
	Pane  string
	Block string
	At    time.Time
}

// sameAnswerWithin is how long an identical prompt on the same pane is
// refused after it was answered.
const sameAnswerWithin = 2 * time.Second

// replyBox is the one-line input of `r`.
type replyBox struct {
	Open  bool
	Input textinput.Model
	Who   answerTarget
	// ColdWarned is true once the box has warned that the agent's prompt cache
	// is cold; the next Enter sends.
	ColdWarned bool
	// LeadID, for a reply to a lead on behalf of a blocked worker, is the lead's
	// session id. The box is bound to the lead, not to the row under the cursor.
	LeadID  string
	Prefix  string // typed in front of the text ("Re <worker>: ")
	Probing bool   // the screen is being looked at before the box opens
}

// answerTarget is an agent Arbor may type into.
type answerTarget struct {
	Name    string // its tmux session
	Program string // tmuxdesk.ProgramClaude or tmuxdesk.ProgramCodex
	Pane    tmuxdesk.Target
	// Shown is the name its row shows, which the notices use (an agent the
	// owner started by hand as --name hd in session hand is hd on its row).
	Shown string
}

// shownName is the name a notice gives the agent of t: its row's, else its
// tmux session's.
func (t answerTarget) shownName() string {
	if t.Shown != "" {
		return t.Shown
	}
	return t.Name
}

// answerTargetFor says which pane an agent row can be answered in. When it
// cannot be, the second result says why, in words for a notice.
func (m *State) answerTargetFor(row Row) (answerTarget, string) {
	t, why := m.answerTargetOf(row)
	if why == "" && row.Name != "" {
		t.Shown = row.Name
	}
	return t, why
}

// answerTargetOf is answerTargetFor without the row's name.
func (m *State) answerTargetOf(row Row) (answerTarget, string) {
	a := &m.agents
	switch {
	case row.Head || row.Worktree != "" || row.NodeID != "" || row.ProjectID == RecentKey:
		return answerTarget{}, "Select an agent in a tmux session first"
	case row.Runtime == runtimeCodex:
		for _, p := range a.CodexPanes {
			if p.Name == row.TmuxName && p.PaneID != "" {
				return m.checkedTarget(answerTarget{Name: p.Name, Program: tmuxdesk.ProgramCodex, Pane: tmuxdesk.Target{PaneID: p.PaneID, Session: p.Name}})
			}
		}
		return answerTarget{}, "Arbor can't tell which pane that Codex agent is in"
	case row.Session == nil:
		// An agent Arbor started that sits on Claude's Code Mode or folder
		// trust question has no conversation yet; its recorded pane is the one
		// to answer in.
		if st, ok := a.Started[row.TmuxName]; ok && (st.Startup || st.Trust) && st.Pane != "" && st.PID > 1 && (st.Program == "" || st.Program == tmuxdesk.ProgramClaude) {
			return m.checkedTarget(answerTarget{Name: row.TmuxName, Program: tmuxdesk.ProgramClaude, Pane: tmuxdesk.Target{PaneID: st.Pane, Session: row.TmuxName, PID: st.PID}})
		}
		return answerTarget{}, "Arbor can't tell which pane that agent is in"
	}
	s := *row.Session
	if n := m.host.ClaudeNodeIn(row.ProjectID, s.ID); n != nil && !n.Outside && n.Process.ReplacedPID > 1 && n.Process.ReplacedPID == s.PID &&
		n.Process.TmuxPane != "" && n.Process.TmuxSession != "" && n.Process.TmuxPID > 1 {
		// The row is still the process a :close or :restart just replaced: the
		// reply goes to the agent Arbor started in its place (case "reply right after close" in agent-tracking.md).
		return m.checkedTarget(answerTarget{Name: n.Process.TmuxSession, Program: tmuxdesk.ProgramClaude, Pane: tmuxdesk.Target{PaneID: n.Process.TmuxPane, Session: n.Process.TmuxSession, PID: n.Process.TmuxPID}})
	}
	name, pane := a.TmuxNames[s.ID], a.TmuxPanes[s.ID]
	if name == "" || pane == "" || s.PID <= 1 {
		return answerTarget{}, "That's one of your own terminals; Arbor only answers agents it found in tmux"
	}
	return m.checkedTarget(answerTarget{Name: name, Program: tmuxdesk.ProgramClaude, Pane: tmuxdesk.Target{PaneID: pane, Session: name, PID: s.PID}})
}

// checkedTarget refuses Arbor's own pane and a Desk that is not there. An
// agent in another pane of the session Arbor runs in (a window the owner
// opened there by hand) is answered like any other.
func (m *State) checkedTarget(t answerTarget) (answerTarget, string) {
	switch {
	case m.desk == nil || !m.desk.Available():
		return answerTarget{}, "tmux isn't available, so Arbor can't type into agents"
	case m.ownPane() == "" && m.arborItself(t.Pane.PaneID, t.Pane.Session):
		return answerTarget{}, "That's in the session Arbor runs in, and tmux doesn't say which pane is Arbor's; Arbor never types there"
	case m.arborItself(t.Pane.PaneID, t.Pane.Session):
		return answerTarget{}, "That's Arbor's own pane; Arbor never types into it"
	}
	return t, ""
}

// ownPane is the tmux pane Arbor itself runs in, "" outside tmux or when
// tmux did not say (TMUX_PANE).
func (m *State) ownPane() string {
	if m.desk == nil || m.desk.Getenv == nil || !m.desk.InTmux() {
		return ""
	}
	return m.desk.Getenv("TMUX_PANE")
}

// arborItself reports whether the pane is Arbor's own. Only when Arbor's pane
// is not known is every pane of Arbor's session taken for Arbor (the old,
// session-wide rule), since any of them could be it.
func (m *State) arborItself(pane, session string) bool {
	if own := m.ownPane(); own != "" {
		return pane == own
	}
	return session != "" && session == m.agents.OwnSession
}

// selectedPrompt is the prompt read from the selected agent's identified pane
// at the last preview, and the target it can be answered in. ok is false when
// there is no prompt Arbor may answer, or when it was read from some other
// pane than the target's.
func (m *State) selectedPrompt() (p tmuxdesk.Prompt, t answerTarget, ok bool) {
	row, found := m.CursorRow()
	if !found || row.TmuxName == "" {
		return p, t, false
	}
	pre := m.agents.Preview
	if pre.Name == "" || pre.Name != row.TmuxName {
		return p, t, false // the prompt was read for another agent
	}
	t, why := m.answerTargetFor(row)
	if why != "" || pre.Pane != t.Pane.PaneID || pre.Prompt.PaneID != t.Pane.PaneID {
		return p, t, false
	}
	return pre.Prompt, t, true
}

// probeTarget is the pane the preview command reads, the selected agent's
// identified pane; the zero value when the row has none.
func (m *State) probeTarget() tmuxdesk.Target {
	row, ok := m.CursorRow()
	if !ok || row.TmuxName == "" {
		return tmuxdesk.Target{}
	}
	t, why := m.answerTargetFor(row)
	if why != "" {
		return tmuxdesk.Target{}
	}
	return t.Pane
}

// now is the clock of answering (the tests move it through agents.Now).
func (m *State) now() time.Time {
	if m.agents.Now != nil {
		return m.agents.Now()
	}
	return time.Now()
}

// ---- keys ----

// answerKey handles the keys of answering: the reply box when it is open,
// then `r` and the option digits. The bool is true when it used the key.
func (m *State) answerKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if m.agents.Answer.Reply.Open {
		return m.replyKey(msg), true
	}
	key := msg.String()
	if m.agents.Answer.Mode.On {
		// Answer mode: the next key is the whole conversation. A digit answers
		// (if the options are still the ones the mode was opened for); any
		// other key, Esc included, leaves the mode and types nothing.
		valid := m.modeValid()
		m.agents.Answer.Mode = answerMode{}
		if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
			if !valid {
				m.host.SetNotice("The options changed; look again")
				return nil, true
			}
			n := int(key[0] - '0')
			cmd, used := m.answerDigit(n)
			if !used { // never a silent key: say why nothing was pressed
				m.host.SetNotice("There is no option " + strconv.Itoa(n) + "; nothing was pressed")
			}
			return cmd, true
		}
		return nil, true
	}
	switch key {
	case "r":
		return m.beginReply(), true
	case answerKeyName:
		return m.beginAnswerMode(), true
	}
	// A digit by itself never answers: 1 to 5 stay the view keys.
	return nil, false
}

// answerKeyName is the key that starts answer mode. ("o" is the project
// switcher in every view, so it is the capital A.)
const answerKeyName = "A"

// answerMode is "the next digit answers": it is on from the key until the
// next key, and is tied to the pane and the exact prompt it was opened for.
type answerMode struct {
	On    bool
	View  common.ViewKind // the view A was pressed in: the digit only answers there
	Pane  string
	Block string
}

// beginAnswerMode is A: with options listed for the selected agent, the next
// digit answers them.
func (m *State) beginAnswerMode() tea.Cmd {
	p, t, ok := m.selectedPrompt()
	if ok && m.shownBeside(t.Pane.PaneID) {
		m.host.SetNotice(openBesideNote)
		return nil
	}
	if !ok || !p.Answerable() {
		m.host.SetNotice("No numbered options to answer here")
		return nil
	}
	m.agents.Answer.Mode = answerMode{On: true, View: m.host.View(), Pane: t.Pane.PaneID, Block: p.Block}
	last := 0
	for _, o := range p.Options {
		last = max(last, o.Number)
	}
	m.host.SetNotice(answerModeHint(last))
	return nil
}

// answerModeHint is the notice while answer mode waits for its digit.
func answerModeHint(last int) string {
	return "Press 1-" + strconv.Itoa(max(last, 1)) + " to answer, Esc to cancel"
}

// modeValid reports whether answer mode is on and still about what is under
// the cursor: the Agents view, the same pane, the same prompt block.
func (m *State) modeValid() bool {
	mode := m.agents.Answer.Mode
	if !mode.On || mode.View != m.host.View() || !m.rowsViewActive() {
		return false
	}
	p, t, ok := m.selectedPrompt()
	return ok && p.Answerable() && t.Pane.PaneID == mode.Pane && p.Block == mode.Block
}

// answerDigit answers the selected agent's prompt with option n. It does
// nothing (false) when no prompt is listed or n is not one of its options,
// so the view numbers keep working.
func (m *State) answerDigit(n int) (tea.Cmd, bool) {
	p, t, ok := m.selectedPrompt()
	if !ok || !p.Answerable() || p.Label(n) == "" {
		return nil, false
	}
	a := &m.agents.Answer
	switch {
	case a.Busy:
		m.host.SetNotice("Still sending the last key")
		return nil, true
	case a.Last.Pane == t.Pane.PaneID && a.Last.Block == p.Block && m.now().Sub(a.Last.At) < sameAnswerWithin:
		m.host.SetNotice("Just answered that one; wait for the screen to update")
		return nil, true
	}
	a.Busy = true
	a.Gen++ // reads that began before this are old
	a.Last = lastAnswer{Pane: t.Pane.PaneID, Block: p.Block, At: m.now()}
	m.agents.Preview.Prompt = tmuxdesk.Prompt{} // not listed again until the screen is read anew
	desk, ctx := m.desk, m.agents.Ctx
	return func() tea.Msg {
		label, err := desk.AnswerChoice(ctx, t.Pane, p, n)
		return AnswerDoneMsg{Name: t.Name, Shown: t.shownName(), Label: label, Err: err}
	}, true
}

// AnswerDoneMsg is the result of pressing an option.
type AnswerDoneMsg struct {
	Name  string // the tmux session answered
	Shown string // the name its row shows, for the notice ("" means Name)
	Label string // "<number> <first words>", as logged
	Err   error
}

// ReplyProbeMsg is the result of looking at the screen before the reply box
// opens.
type ReplyProbeMsg struct {
	Who    answerTarget
	LeadID string
	Prefix string
	Ready  bool
	Why    string // when not ready: what is on the screen, in words
	Err    error
	keySeq int // the key that asked for the box (AskedKeySeq)
}

// ReplyDoneMsg is the result of sending a reply.
type ReplyDoneMsg struct {
	Name  string // the tmux session replied to
	Shown string // the name its row shows, for the notice ("" means Name)
	Cut   bool   // the text was shortened to fit
	Err   error
	// Box is true for a reply the owner typed in the reply box (r), not one
	// sent for them (an agent fold's summary, a reply for a worker in one go).
	Box bool
}

// beginReply is `r`: look at the selected agent's screen, and open the box if
// it is idle at its input line.
func (m *State) beginReply() tea.Cmd {
	row, ok := m.CursorRow()
	if !ok {
		return nil
	}
	t, why := m.answerTargetFor(row)
	if why != "" {
		m.host.SetNotice(why)
		return nil
	}
	if m.shownBeside(t.Pane.PaneID) {
		m.host.SetNotice(openBesideNote)
		return nil
	}
	return m.probeThenReply(t, "", "")
}

// leadTarget is the pane of a lead's agent, by its Claude Code session id.
func (m *State) leadTarget(leadSessionID string) (answerTarget, string) {
	s := m.sessionByID(leadSessionID)
	if s == nil {
		return answerTarget{}, "That lead is gone already"
	}
	t, why := m.answerTargetFor(Row{Session: s, TmuxName: m.tmuxNameOf(s.ID)})
	if why == "" && m.shownBeside(t.Pane.PaneID) {
		return answerTarget{}, openBesideNote
	}
	return t, why
}

// BeginReplyToLead opens the reply box on a lead's agent for a blocked worker:
// what is sent starts with "Re <worker description>: ". The
// crew code calls it on `r` over a blocked worker. leadSessionID is the lead's
// Claude Code session id; the lead must be an agent in tmux. The box is bound
// to the lead, so it works with the cursor on the worker's row; the crew code
// draws it with ReplyLines.
func (m *State) BeginReplyToLead(leadSessionID, workerDesc string) tea.Cmd {
	t, why := m.leadTarget(leadSessionID)
	if why != "" {
		m.host.SetNotice(why)
		return nil
	}
	return m.probeThenReply(t, "Re "+common.CleanLine(workerDesc, 80)+": ", leadSessionID)
}

// ReplyToLead sends text to a lead's agent for a blocked worker, in one go
// (the caller got the text from the user's explicit action). It checks the
// lead's screen just before, like every other reply.
func (m *State) ReplyToLead(leadSessionID, workerDesc, text string) tea.Cmd {
	cmd, _ := m.SendToAgent("claude:"+leadSessionID, "Re "+common.CleanLine(workerDesc, 80)+": ", text)
	return cmd
}

// probeThenReply reads the screen (off the Update loop) to see whether the
// agent is idle at its input line.
func (m *State) probeThenReply(t answerTarget, prefix, leadID string) tea.Cmd {
	box := &m.agents.Answer.Reply
	if box.Probing {
		return nil
	}
	box.Probing = true
	desk, ctx, seq := m.desk, m.agents.Ctx, m.keySeq
	return func() tea.Msg {
		screen, err := desk.CapturePaneByID(ctx, t.Pane.PaneID, 60)
		if err != nil {
			return ReplyProbeMsg{Who: t, Err: err, keySeq: seq}
		}
		ok, why := tmuxdesk.ReplyReady(screen, t.Program)
		return ReplyProbeMsg{Who: t, LeadID: leadID, Prefix: prefix, Ready: ok, Why: why, keySeq: seq}
	}
}

// boxAgentUnderCursor is true when the open box belongs to the row under the
// cursor (a box bound to a lead belongs to the lead, wherever the cursor is).
func (m *State) boxAgentUnderCursor(who answerTarget, leadID string) bool {
	if !m.rowsViewActive() {
		return false
	}
	if leadID != "" {
		return true
	}
	row, ok := m.CursorRow()
	return ok && row.TmuxName == who.Name
}

// replyKey takes a key while the reply box is open.
func (m *State) replyKey(msg tea.KeyMsg) tea.Cmd {
	box := &m.agents.Answer.Reply
	if !m.boxAgentUnderCursor(box.Who, box.LeadID) {
		m.closeReply() // the agent is not under the cursor any more
		return nil
	}
	switch msg.String() {
	case "esc":
		m.closeReply()
		return nil
	case "enter":
		text := strings.TrimSpace(box.Input.Value())
		if text == "" {
			m.closeReply()
			return nil
		}
		if why := tmuxdesk.ReplyPrefixProblem(box.Prefix + text); why != "" {
			m.host.SetNotice("The reply " + why) // the box stays open to edit it
			return nil
		}
		if !box.ColdWarned {
			if note := m.coldReplyWarning(box); note != "" {
				box.ColdWarned = true // the box stays open: Enter again sends
				m.host.SetNotice(note)
				return nil
			}
		}
		who, leadID, prefix := box.Who, box.LeadID, box.Prefix
		m.closeReply()
		return m.sendReply(who, leadID, prefix+text)
	}
	var cmd tea.Cmd
	box.Input, cmd = box.Input.Update(msg)
	return cmd
}

// coldReplyWarning is the one warning a reply gets when the agent's prompt
// cache is probably cold: the reply would re-read the whole
// conversation at full price, and folding the agent or starting fresh is
// cheaper. It is "" when the cache is warm or the size is not known (nothing
// is said rather than a guess).
func (m *State) coldReplyWarning(box *replyBox) string {
	key := ""
	if box.LeadID != "" {
		if s := m.sessionByID(box.LeadID); s != nil {
			key = "claude:" + s.ID
		}
	} else if row, ok := m.CursorRow(); ok {
		key = row.Key
	}
	fig, ok := m.agents.Tokens[key]
	if !ok || fig.Tokens <= 0 || !fig.Cold(m.QuietNow(time.Time{})) {
		return ""
	}
	return "Its cache is cold, so this reply re-reads about " + tokens.Count(fig.Tokens) + " tokens; fold or start fresh instead? Enter sends anyway, Esc cancels"
}

// closeReply puts the box away.
func (m *State) closeReply() {
	box := &m.agents.Answer.Reply
	box.Open = false
	box.ColdWarned = false
	box.Input.Blur()
	box.Input.SetValue("")
}

// ReplyOpen reports whether the reply box has the keyboard.
func (m *State) ReplyOpen() bool { return m.agents.Answer.Reply.Open }

// ReplyLines are the lines that draw the open reply box (nil when it is
// closed), for the right pane of a row that is not a plain agent row.
func (m *State) ReplyLines() []string {
	box := m.agents.Answer.Reply
	if !box.Open {
		return nil
	}
	return []string{"Reply to " + common.CleanLine(box.Who.shownName(), 40) + " (Enter sends, Esc cancels):", box.Input.View()}
}

// UpdateReplyInput gives the box the input's own traffic (its cursor blink).
func (m *State) UpdateReplyInput(msg tea.Msg) tea.Cmd {
	box := &m.agents.Answer.Reply
	if !box.Open {
		return nil
	}
	var cmd tea.Cmd
	box.Input, cmd = box.Input.Update(msg)
	return cmd
}

// sendReply sends text to the agent as one pasted message, off the Update
// loop. The target is worked out again from the current poll first: it must
// still be the same pane the box was opened for. tmuxdesk then cleans and caps
// the text and looks at the screen before and after the paste.
func (m *State) sendReply(t answerTarget, leadID, text string) tea.Cmd {
	return m.sendResolved(t, func() (answerTarget, string) {
		if leadID != "" {
			return m.leadTarget(leadID)
		}
		if row, ok := m.CursorRow(); ok {
			return m.answerTargetFor(row)
		}
		return answerTarget{}, "Select an agent first"
	}, text, true)
}

// sendResolved is the one place text is typed into an agent. resolve works out
// the target again from the current poll; it must still be the same pane t was
// chosen for. Every caller (the reply box, a reply for a blocked worker, an agent
// fold's summary) goes through here and then through tmuxdesk's Reply.
// box says the owner typed it in the reply box (ReplyDoneMsg.Box).
func (m *State) sendResolved(t answerTarget, resolve func() (answerTarget, string), text string, box bool) tea.Cmd {
	now, why := resolve()
	if why == "" && now.Pane != t.Pane {
		why = "The agent changed; press r again"
	}
	if why != "" {
		m.host.SetNotice(why)
		return nil
	}
	a := &m.agents.Answer
	if a.Busy {
		m.host.SetNotice("Still sending the last message")
		return nil
	}
	a.Busy = true
	a.Gen++
	m.agents.Preview.Prompt = tmuxdesk.Prompt{}
	desk, ctx := m.desk, m.agents.Ctx
	return func() tea.Msg {
		cut, err := desk.Reply(ctx, t.Pane, t.Program, text)
		return ReplyDoneMsg{Name: t.Name, Shown: t.shownName(), Cut: cut, Err: err, Box: box}
	}
}

// ---- results ----

// AnswerSent reports whether msg is the good end of an answer the owner gave
// by hand: a numbered answer (A and a digit) or a reply typed in the reply box
// (r), sent without an error. name is the tmux session that was answered. A
// failed send, an agent fold's summary and a reply sent for the owner are not.
func AnswerSent(msg tea.Msg) (name string, ok bool) {
	switch msg := msg.(type) {
	case AnswerDoneMsg:
		return msg.Name, msg.Err == nil
	case ReplyDoneMsg:
		return msg.Name, msg.Err == nil && msg.Box
	}
	return "", false
}

// handleAnswerMsg takes the three results above.
func (m *State) handleAnswerMsg(msg tea.Msg) tea.Cmd {
	a := &m.agents.Answer
	switch msg := msg.(type) {
	case AnswerDoneMsg:
		a.Busy = false
		name := common.CleanLine(firstText(msg.Shown, msg.Name), common.MaxTitleRunes)
		if msg.Err != nil {
			m.host.SetNotice(answerFailure("answer", msg.Err))
			return tea.Batch(m.pollNow(), m.fetchPreview())
		}
		label := common.CleanLine(msg.Label, 60) // "2 Yes, and don't ask again": no command or path
		m.host.SetNotice("Answered " + name + ": " + label)
		m.logAnswer(msg.Name, "answered "+name+": "+label)
		return tea.Batch(m.pollNow(), m.fetchPreview())
	case ReplyDoneMsg:
		a.Busy = false
		name := common.CleanLine(firstText(msg.Shown, msg.Name), common.MaxTitleRunes)
		if msg.Err != nil {
			m.host.SetNotice(answerFailure("send the reply", msg.Err))
			return tea.Batch(m.pollNow(), m.fetchPreview())
		}
		note := "Replied to " + name
		if msg.Cut {
			note += " (cut to " + strconv.Itoa(tmuxdesk.MaxReplyRunes) + " characters)"
		}
		m.host.SetNotice(note)
		m.logAnswer(msg.Name, "replied to "+name) // never the text
		return tea.Batch(m.pollNow(), m.fetchPreview())
	case ReplyProbeMsg:
		a.Reply.Probing = false
		switch {
		case msg.Err != nil:
			m.host.SetNotice(answerFailure("read the screen", msg.Err))
		case !msg.Ready:
			m.host.SetNotice(msg.Why)
		default:
			m.openReply(msg)
		}
	}
	return nil
}

// openReply opens the box for the agent, if it is still under the cursor (a
// box for a lead needs only the Agents view).
func (m *State) openReply(msg ReplyProbeMsg) {
	if !m.boxAgentUnderCursor(msg.Who, msg.LeadID) {
		m.host.SetNotice("The cursor moved; press r again")
		return
	}
	in := ui.NewInput()
	in.Prompt = "> "
	in.CharLimit = tmuxdesk.MaxReplyRunes
	in.Focus()
	m.agents.Answer.Reply = replyBox{Open: true, Input: in, Who: msg.Who, LeadID: msg.LeadID, Prefix: msg.Prefix}
}

// logAnswer writes one line to the daily log, under the project of the agent
// in the tmux session that was answered.
func (m *State) logAnswer(session, line string) {
	if err := m.host.LogEventIn(m.projectOfName(session), line); err != nil {
		m.host.SetNotice("Could not write the log: " + common.CleanLine(err.Error(), 80))
	}
}

// answerFailure words a failed answer or reply.
func answerFailure(what string, err error) string {
	switch {
	case errors.Is(err, tmuxdesk.ErrScreenChanged):
		return "The screen changed; look again"
	case errors.Is(err, tmuxdesk.ErrNotAgent):
		return "That pane isn't running the agent any more; nothing was typed"
	case errors.Is(err, context.Canceled):
		return "Stopped before it was sent"
	}
	return "Could not " + what + ": " + common.CleanLine(err.Error(), 100)
}

// ---- the right pane ----

// WaitingSummary is, for the agent row with this key, the prompt it waits on
// in one line ("Bash command: mkdir -p /tmp/x"), when that is the agent whose
// screen was read last (the cursor's, which the inbox points at its selected
// item) and the prompt is one Arbor can answer. "" otherwise.
func (m *State) WaitingSummary(key string) string {
	row, ok := m.CursorRow()
	if !ok || row.Key != key {
		return ""
	}
	p, _, ok := m.selectedPrompt()
	if !ok || !p.Answerable() {
		return ""
	}
	return p.Summary()
}

// WaitingPrompt is the question the agent under the cursor waits on, as the
// one screen's right pane (and the answer panel after A) shows it: what it is
// about, then its numbered options, wrapped to width and fitted in height.
// The options always show; when what the prompt is about does not fit, its
// first lines (the tool, the command's start) and the question stay, and one
// line says how many lines in between are hidden. nil when the cursor's agent
// shows no prompt Arbor can answer (or it is shown beside Arbor, where it is
// answered in its own pane).
func (m *State) WaitingPrompt(width, height int) []string {
	row, ok := m.CursorRow()
	if !ok || row.TmuxName == "" {
		return nil
	}
	d := m.withAnswer(ui.ClaudeDetail{}, row)
	p, _, ok := m.selectedPrompt()
	if d.AnswerOptions == 0 || !ok {
		return nil
	}
	width = max(1, width)
	wrap := func(lines []string) []string {
		var out []string
		for _, l := range lines {
			if l == "" {
				out = append(out, "")
				continue
			}
			out = append(out, ui.WrapText(l, width)...)
		}
		return out
	}
	tail := wrap(d.Answer[max(0, len(d.Answer)-d.AnswerOptions-1):]) // the blank, the header, the options
	above := promptAbove(p, len(p.Above())+1)                        // every line
	if len(above) == 0 {
		return tail
	}
	body, question := wrap(above[:len(above)-1]), wrap(above[len(above)-1:])
	room := height - len(tail)
	if len(body)+len(question) <= room {
		return append(append(body, question...), tail...)
	}
	marker := len(wrap([]string{hiddenLine(len(body))})) // the most room the line takes
	keep := min(max(0, room-len(question)-marker), len(body))
	hidden := len(body) - keep
	out := append(body[:keep:keep], wrap([]string{hiddenLine(hidden)})...)
	return append(append(out, question...), tail...)
}

// maxPromptRunes is the most characters of one prompt line Arbor keeps (the
// pane wraps them; a longer line is cut, which hiddenLine does not count).
const maxPromptRunes = 600

// hiddenLine says that n lines of a prompt are not shown.
func hiddenLine(n int) string {
	return "… " + common.Plural(n, "more line") + " hidden; Enter shows the whole prompt"
}

// promptAbove is what a prompt is about, at most limit lines: when it is
// longer, its first lines (the tool, the command's start), one line saying how
// many are hidden, and its last line (the question).
func promptAbove(p tmuxdesk.Prompt, limit int) []string {
	var above []string
	for _, l := range p.Above() {
		above = append(above, common.CleanLine(l, maxPromptRunes))
	}
	if len(above) <= limit || limit < 3 {
		return above
	}
	keep := limit - 2
	out := append(above[:keep:keep], hiddenLine(len(above)-keep-1))
	return append(out, above[len(above)-1])
}

// maxPromptLines is how many lines of a prompt (its question, the command or
// file it is about) the right pane shows above the options.
const maxPromptLines = 8

// withAnswer adds what answering has to say to a tmux agent's details: the
// options, the reply box, or the refusal for a first-run screen.
func (m *State) withAnswer(d ui.ClaudeDetail, row Row) ui.ClaudeDetail {
	t, why := m.answerTargetFor(row)
	if why != "" {
		return d
	}
	if m.shownBeside(t.Pane.PaneID) {
		d.Answer = []string{openBesideNote}
		return d
	}
	if box := m.agents.Answer.Reply; box.Open && box.LeadID == "" && box.Who.Name == t.Name {
		d.Answer = m.ReplyLines()
		return d
	}
	pre := m.agents.Preview
	if pre.Name == row.TmuxName && pre.Name != "" && pre.Pane == t.Pane.PaneID {
		switch p := pre.Prompt; {
		case p.Kind == tmuxdesk.PromptRefused:
			d.Answer = []string{ui.OneLine(p.Refusal)}
			return d
		case p.Answerable() && p.PaneID == t.Pane.PaneID:
			mode := m.modeValid()
			// The question and what it is about, so you can see what you
			// would approve: the tool and the command's start first, the
			// question last, and a line that says so when some are left out.
			// Lines are whole; the pane wraps them.
			d.Answer = append(d.Answer, promptAbove(p, maxPromptLines)...)
			d.Answer = append(d.Answer, "", "Options (A answers):")
			d.AnswerOptions = 1 + len(p.Options)
			mark := "  "
			if mode {
				d.Answer[len(d.Answer)-1] = "Press a number to answer, Esc cancels:"
				mark = "> "
			}
			for _, o := range p.Options {
				d.Answer = append(d.Answer, mark+strconv.Itoa(o.Number)+"  "+common.CleanLine(o.Label, maxPromptRunes))
			}
			last := 0
			for _, o := range p.Options {
				last = max(last, o.Number)
			}
			d.AnswerKeys = ui.AnswerHint(last)
			d.Hint += " " + d.AnswerKeys + "."
			return d
		}
	}
	d.Answer = []string{"r replies to it."}
	return d
}
