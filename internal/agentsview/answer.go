package agentsview

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is answering an agent from the Agents view.
//
// The idea in plain words: an agent in a tmux pane sometimes stops and asks
// "may I run this?". You can answer it here without jumping in. When the
// agent's screen shows one of the prompts Arbor knows, the right pane
// lists its numbered options and pressing a number presses it for you. `r`
// opens a box of several lines and sends what you type as a new message
// (Enter sends; Ctrl+J or Alt+Enter starts a new line). Arbor never
// types on its own: only on these keys, only into a pane it has identified as
// an agent of that program, and only after looking at the screen once more
// to see it is still what you chose from (tmuxdesk/answer.go has the checks).

// answerState is what answering remembers. All of it is memory only.
type answerState struct {
	Reply replyBox
	// Mode is answer mode (the A key).
	Mode answerMode
	Read readWait
	// Busy is true while a key or a reply is being typed, so a second one
	// cannot follow before the first is done.
	Busy bool
	// Gen counts the answers sent. A screen read that began before one is
	// dropped (handlePreview), so an old prompt is never shown as new.
	Gen int
	// Last is the prompt that was answered last, and when.
	Last    lastAnswer
	Unshown string
	// All is the offer to answer the other agents that show the same
	// question (answer_all.go).
	All answerAll
	// Sending is the reply box's text while it is being sent, to give it
	// back when nothing was typed into the agent; Kept is such a text that
	// could not go back into the box at once (the cursor had moved on, or
	// another box was open): r on that agent brings it back. KeptBefore are
	// the texts kept before that one, oldest first (kept.go).
	Sending, Kept *keptReply
	KeptBefore    []*keptReply
	Wait          replyWaitState
	Inputs        int
	// Held is the held messages: written to a working agent, sent when it
	// is at rest (held.go).
	Held    heldState
	Project projectReply
}

type replyWaitState struct {
	claim   *atomic.Int32
	stop    context.CancelFunc
	waiting bool
}

// keptReply is the text of the reply box and what it was for.
type keptReply struct {
	Who                  answerTarget
	LeadID, Prefix, Text string
	ColdWarned           bool
	Owed                 string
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

// replyBox is the input of `r`: several lines for a Claude agent (they
// arrive as lines), one line for a Codex agent (its line breaks become
// spaces).
type replyBox struct {
	Open  bool
	Input replyArea
	Gone  bool
	// Limit is the most characters the box sends: the limit of what is sent
	// (tmuxdesk.MaxMessageRunes for Claude, MaxReplyRunes for Codex) less the
	// prefix.
	Limit int
	// Width is the width the box was drawn at last (its rows wrap there); Top
	// is the first of its rows shown (it scrolls past ui.ReplyBoxRows).
	Width int
	Top   int
	Who   answerTarget
	// ColdWarned is true once the box has warned that the agent's prompt cache
	// is cold; the next Enter sends.
	ColdWarned bool
	// LeadID, for a reply to a lead on behalf of a blocked worker, is the lead's
	// session id. The box is bound to the lead, not to the row under the cursor.
	LeadID  string
	Prefix  string // typed in front of the text ("Re <worker>: ")
	Probing bool   // the screen is being looked at before the box opens
	// Hold is what Enter does: send, hold a new message for a working agent,
	// or change the held one (held.go). HoldProject and HoldConv are the
	// agent's project and conversation when the box opened, HoldID the id
	// of the held message being changed, HoldNote what happens to it.
	Hold        holdMode
	HoldProject string
	HoldConv    string
	HoldID      string
	HoldNote    string
	HoldWas     string
	HoldFirst   bool
	HoldEdited  bool
	HoldOpened  string
	HoldCut     bool
	HoldOwed    *workspace.StartNote
	Project     string
}

// replyArea is the box's editor (bubbles' textarea, set up by
// ui.NewReplyArea), made on first use: a zero textarea panics, and a box that
// is set open by hand (a test's) must still take text.
type replyArea struct {
	textarea.Model
	made bool
}

// ready is the editor, made (and focused) if it was not yet.
func (a *replyArea) ready() *textarea.Model {
	if !a.made {
		a.Model, a.made = ui.NewReplyArea(), true
		a.Model.Focus()
	}
	return &a.Model
}

// SetValue replaces the box's text.
func (a *replyArea) SetValue(s string) { a.ready().SetValue(s) }

// Value is the box's text.
func (a *replyArea) Value() string { return a.ready().Value() }

// answerTarget is an agent Arbor may type into.
type answerTarget struct {
	Name    string // its tmux session
	Program string // tmuxdesk.ProgramClaude or tmuxdesk.ProgramCodex
	Pane    tmuxdesk.Target
	// Shown is the name its row shows, which the notices use (an agent the
	// owner started by hand as --name hd in session hand is hd on its row).
	Shown    string
	Replaced bool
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
	if why == "" {
		t.Pane.RecordPID, t.Pane.RecordStart = m.recordProcess(row)
	}
	if why == "" && row.Name != "" {
		t.Shown = row.Name
	}
	return t, why
}

func (m *State) recordProcess(row Row) (pid int, start string) {
	if tracking.ListsByProcess(row.Runtime) {
		return 0, ""
	}
	key := row.Key
	if key == "" {
		key = programs.ByRuntime(row.Runtime).RowKey(row.TmuxName)
	}
	for _, p := range m.host.ProjectTrees() {
		if row.ProjectID != "" && p.ID != row.ProjectID || p.Tree == nil {
			continue
		}
		n := tracking.RowRecord(slices.Collect(maps.Values(p.Tree.State().Nodes)), key)
		if n != nil && !n.Outside && tracking.LiveClaim(n) {
			return n.Process.TmuxPID, n.Process.PaneStart
		}
	}
	return 0, ""
}

func rowKind(row Row) programs.Kind {
	if row.NodeID != "" {
		return programs.ByRuntime(row.RecordRuntime)
	}
	return programs.ByRuntime(row.Runtime)
}

// answerTargetOf is answerTargetFor without the row's name.
func (m *State) answerTargetOf(row Row) (answerTarget, string) {
	a := &m.agents
	switch {
	case row.NodeID != "" && !rowKind(row).Allows(programs.Reply):
		return answerTarget{}, rowKind(row).Rule(programs.Reply).Reason
	case row.Head || row.Worktree != "" || row.NodeID != "" || row.ProjectID == RecentKey:
		return answerTarget{}, "Select an agent in a tmux session first"
	case !programs.ByRuntime(row.Runtime).Allows(programs.Reply):
		return answerTarget{}, programs.ByRuntime(row.Runtime).Rule(programs.Reply).Reason
	case programs.ByRuntime(row.Runtime).IsCodex():
		for _, p := range a.CodexPanes {
			if p.Name == row.TmuxName && p.PaneID != "" {
				return m.checkedTarget(answerTarget{Name: p.Name, Program: tmuxdesk.ProgramCodex, Pane: tmuxdesk.Target{PaneID: p.PaneID, Session: p.Name}})
			}
		}
		return answerTarget{}, "Arbor can't tell which pane that Codex agent is in"
	case programs.ByRuntime(row.Runtime).IsAntigravity() || programs.ByRuntime(row.Runtime).IsGrok() || programs.ByRuntime(row.Runtime).IsMuse():
		k := programs.ByRuntime(row.Runtime)
		for _, p := range a.BasicPanes {
			if p.Name == row.TmuxName && p.PaneID != "" && programs.ByRuntime(p.Runtime).ID == k.ID {
				return m.checkedTarget(answerTarget{Name: p.Name, Program: k.Program, Pane: tmuxdesk.Target{PaneID: p.PaneID, Session: p.Name}})
			}
		}
		return answerTarget{}, "Arbor can't tell which pane that " + k.Name + " agent is in"
	case programs.ByRuntime(row.Runtime).IsOpenCode():
		k := programs.ByRuntime(row.Runtime)
		for _, p := range a.OpenCodePanes {
			if p.Name == row.TmuxName && p.PaneID != "" {
				return m.checkedTarget(answerTarget{Name: p.Name, Program: k.Program, Pane: tmuxdesk.Target{PaneID: p.PaneID, Session: p.Name}})
			}
		}
		return answerTarget{}, "Arbor can't tell which pane that " + k.Name + " agent is in"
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
		cards, _ := m.cardOps()
		return m.checkedTarget(answerTarget{Name: n.Process.TmuxSession, Program: tmuxdesk.ProgramClaude, Pane: tmuxdesk.Target{PaneID: n.Process.TmuxPane, Session: n.Process.TmuxSession, PID: n.Process.TmuxPID, Cards: cards, Conversation: n.ResumeID}, Replaced: true})
	}
	name, pane := a.TmuxNames[s.ID], a.TmuxPanes[s.ID]
	if name == "" || pane == "" || s.PID <= 1 {
		return answerTarget{}, "That's one of your own terminals; Arbor only answers agents it found in tmux"
	}
	return m.checkedTarget(answerTarget{Name: name, Program: tmuxdesk.ProgramClaude, Pane: tmuxdesk.Target{PaneID: pane, Session: name, PID: s.PID, Start: a.restore.starts[s.ID]}})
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
	if why != "" || pre.Pane != t.Pane.PaneID || pre.Prompt.PaneID != t.Pane.PaneID || !promptOfProgram(pre.Prompt, programs.ByProgram(t.Program)) {
		return p, t, false
	}
	return pre.Prompt, t, true
}

// probeTarget is the pane the preview command reads, the selected agent's
// identified pane; the zero value when the row has none.
func (m *State) probeTarget() tmuxdesk.Target {
	pane, _ := m.probeAgent()
	return pane
}

func (m *State) probeAgent() (pane tmuxdesk.Target, program string) {
	row, ok := m.previewRow()
	if !ok || row.TmuxName == "" {
		return tmuxdesk.Target{}, ""
	}
	t, why := m.answerTargetFor(row)
	if why != "" {
		return tmuxdesk.Target{}, ""
	}
	return t.Pane, t.Program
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
	if m.agents.Answer.Read.On {
		if cmd, used := m.readWaitKey(msg); used {
			return cmd, true
		}
	}
	key := msg.String()
	if m.agents.Answer.Mode.On {
		// Answer mode: the next key is the whole conversation. A digit answers
		// (if the options are still the ones the mode was opened for); any
		// other key, Esc included, leaves the mode and types nothing.
		valid := m.modeValid()
		mode := m.agents.Answer.Mode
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
		if m.host.Notice() == mode.Hint {
			m.host.SetNotice("Answer cancelled; nothing was pressed")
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
	Hint  string
	Key   string
	Tag   string
}

// beginAnswerMode is A: with options listed for the selected agent, the next
// digit answers them.
func (m *State) beginAnswerMode() tea.Cmd { return m.openAnswerMode(true, "") }

func (m *State) openAnswerMode(mayWait bool, tag string) tea.Cmd {
	if row, ok := m.CursorRow(); ok && !rowKind(row).Allows(programs.Reply) {
		m.host.SetNotice(rowKind(row).Rule(programs.Reply).Reason)
		return nil
	} else if ok && !rowKind(row).Has(programs.NumberedAnswers) {
		m.host.SetNotice(rowKind(row).Lacks(programs.NumberedAnswers))
		return nil
	}
	p, t, ok := m.selectedPrompt()
	if ok && m.shownBeside(t.Pane.PaneID) {
		m.host.SetNotice(openBesideNote)
		return nil
	}
	if mayWait && (!ok || !p.Answerable()) {
		if cmd, waiting := m.waitForRead(true); waiting {
			return cmd
		}
	}
	if !ok || !p.Answerable() {
		if row, found := m.CursorRow(); found {
			if why := questionElsewhere(row); why != "" {
				m.host.SetNotice(why)
				return nil
			}
			if why := refusalFor(rowKind(row), p); ok && rowKind(row).AnswersCardOnly() && why != "" {
				m.host.SetNotice(why)
				return nil
			}
		}
		m.host.SetNotice("No numbered options to answer here")
		return nil
	}
	key := ""
	if row, ok := m.CursorRow(); ok {
		key = row.Key
	}
	m.agents.Answer.Mode = answerMode{On: true, View: m.host.View(), Pane: t.Pane.PaneID, Block: p.Block, Hint: answerModeHint(optionDigits(p)), Key: key, Tag: tag}
	m.host.SetNotice(m.agents.Answer.Mode.Hint)
	return nil
}

// answerModeHint is the notice while answer mode waits for its digit.
func answerModeHint(digits string) string {
	return "Press " + digits + " to answer, Esc to cancel"
}

// AnswerNotice is the notice to draw for notice: the answer mode's own names
// no number while the question has no room and a number would be refused.
func (m *State) AnswerNotice(notice string) string {
	a := &m.agents.Answer
	if a.Mode.On && notice == a.Mode.Hint && a.Unshown != "" && a.Unshown == a.Mode.Block {
		return "Too short to answer; Esc to cancel"
	}
	return notice
}

// optionDigits says which digits answer p, only those: "1-3", or "1-3 or 5"
// when a number is left out (a choice dialog's "Type something").
func optionDigits(p tmuxdesk.Prompt) string {
	var nums []int
	for _, o := range p.Options {
		nums = append(nums, o.Number)
	}
	slices.Sort(nums)
	var runs []string
	for i := 0; i < len(nums); {
		j := i
		for j+1 < len(nums) && nums[j+1] == nums[j]+1 {
			j++
		}
		run := strconv.Itoa(nums[i])
		if j > i {
			run += "-" + strconv.Itoa(nums[j])
		}
		runs = append(runs, run)
		i = j + 1
	}
	switch len(runs) {
	case 0:
		return "1"
	case 1:
		return runs[0]
	}
	return strings.Join(runs[:len(runs)-1], ", ") + " or " + runs[len(runs)-1]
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
	case a.Unshown != "" && a.Unshown == p.Block:
		m.host.SetNotice(tooShortForSubject)
		return nil, true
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
	m.agents.Preview.Question = tmuxdesk.Question{}
	m.agents.Preview.Prompt = tmuxdesk.Prompt{} // not listed again until the screen is read anew
	desk, ctx := m.desk, m.agents.Ctx
	return func() tea.Msg {
		label, err := desk.AnswerChoice(ctx, t.Pane, p, n)
		return AnswerDoneMsg{Name: t.Name, Shown: t.shownName(), Label: label, Err: err, prompt: p, digit: n, pane: t.Pane.PaneID}
	}, true
}

// AnswerDoneMsg is the result of pressing an option.
type AnswerDoneMsg struct {
	Name  string // the tmux session answered
	Shown string // the name its row shows, for the notice ("" means Name)
	Label string // "<number> <first words>", as logged
	Err   error
	// The question that was answered, the digit and the pane, for the offer
	// to answer the other agents that show the same question (answer_all.go).
	prompt tmuxdesk.Prompt
	digit  int
	pane   string
}

// ReplyProbeMsg is the result of looking at the screen before the reply box
// opens.
type ReplyProbeMsg struct {
	Who    answerTarget
	LeadID string
	Prefix string
	Ready  bool
	Why    string // when not ready: what is on the screen, in words
	// Reason is why not, as a value: a working agent gets the box that holds
	// the message (held.go).
	Reason tmuxdesk.NotReady
	Err    error
	keySeq int // the key that asked for the box (AskedKeySeq)
}

// ReplyDoneMsg is the result of sending a reply.
type ReplyDoneMsg struct {
	Name  string // the tmux session replied to
	Shown string // the name its row shows, for the notice ("" means Name)
	Cut   bool   // the text was shortened to fit
	Limit int    // the most characters it may have (for the notice of a cut)
	Err   error
	// Box is true for a reply the owner typed in the reply box (r), not one
	// sent for them (an agent fold's summary, a reply for a worker in one go).
	Box     bool
	Stopped bool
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
	m.agents.Answer.projectKept(t.Name)
	if held, _ := m.HeldOf(row); held { // its held message, to change or drop (held.go)
		m.openHold(t, row, holdEdit)
		if n := m.keptFor(t, "", ""); n > 0 {
			m.host.SetNotice("This is the held message; " + common.Plural(n, "message") + " not sent before " + map[bool]string{true: "is", false: "are"}[n == 1] + " kept too: r again once this one is sent or dropped")
		}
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
	return m.probeThenReply(t, workerPrefix(workerDesc), leadSessionID)
}

// ReplyToLead sends text to a lead's agent for a blocked worker, in one go
// (the caller got the text from the user's explicit action). It checks the
// lead's screen just before, like every other reply.
func (m *State) ReplyToLead(leadSessionID, workerDesc, text string) tea.Cmd {
	cmd, _ := m.SendToAgent(programs.ClaudeKey(leadSessionID), "Re "+common.CleanLine(workerDesc, 80)+": ", text)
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
		if why := parkedRefusal(desk.ShowsConversation(ctx, t.Pane)); why != "" {
			return ReplyProbeMsg{Who: t, LeadID: leadID, Prefix: prefix, Why: why, Reason: tmuxdesk.NotReadyNoInput, keySeq: seq}
		}
		reason, why := tmuxdesk.ReplyReadiness(screen, t.Program)
		return ReplyProbeMsg{Who: t, LeadID: leadID, Prefix: prefix, Ready: reason == tmuxdesk.Ready, Why: why, Reason: reason, keySeq: seq}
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
	away := !m.boxAgentUnderCursor(box.Who, box.LeadID)
	if away && !box.Gone && box.LeadID == "" && !m.listed(box.Who.Name) {
		box.Gone = true
	}
	if away && !box.Gone {
		m.keepBox() // the agent is not under the cursor any more
		return nil
	}
	if box.Hold != holdNone { // Enter holds the message (held.go)
		if cmd, used := m.holdKey(msg); used {
			return cmd
		}
	}
	switch msg.String() {
	case "esc":
		typed, more := strings.TrimSpace(box.Input.Value()) != "", ""
		if !away {
			more = m.moreKept(box.Who, box.LeadID, box.Prefix)
		}
		m.closeReply()
		if typed {
			m.host.SetNotice("Nothing sent" + more)
		}
		return nil
	case "enter":
		if away {
			m.host.SetNotice(goneBoxNote(box.Who))
			return nil
		}
		text := strings.TrimSpace(box.Input.Value())
		if text == "" {
			m.closeReply()
			m.host.SetNotice("Nothing sent: the box was empty")
			return nil
		}
		if why := tmuxdesk.ReplyPrefixProblem(box.Prefix + text); why != "" {
			m.host.SetNotice("The reply " + why) // the box stays open to edit it
			return nil
		}
		if why := tmuxdesk.GrokReplyProblem(box.Prefix + text); programs.ByProgram(box.Who.Program).IsGrok() && why != "" {
			m.host.SetNotice("The reply " + why)
			return nil
		}
		if why := tmuxdesk.OpenCodeReplyProblem(box.Prefix + text); programs.ByProgram(box.Who.Program).IsOpenCode() && why != "" {
			m.host.SetNotice("The reply " + why)
			return nil
		}
		if why := ReplyTooLong(box.Who.Program, box.Who.shownName(), box.Prefix+text); why != "" {
			m.host.SetNotice("Not sent: " + why)
			return nil
		}
		if !box.ColdWarned {
			if note := m.coldReplyWarning(box); note != "" {
				box.ColdWarned = true // the box stays open: Enter again sends
				m.host.SetNotice(note)
				return nil
			}
		}
		if m.agents.Answer.Busy {
			m.host.SetNotice("Still sending the last message") // the box stays open
			return nil
		}
		who, leadID, prefix := box.Who, box.LeadID, box.Prefix
		kept := &keptReply{Who: who, LeadID: leadID, Prefix: prefix, Text: box.Input.Value(), ColdWarned: box.ColdWarned}
		m.closeReply()
		m.agents.Answer.Sending = kept
		return m.sendReply(who, leadID, prefix+text)
	}
	if msg.Type == tea.KeyRunes {
		msg.Runes = cleanBoxInput(msg.Runes)
		if len(msg.Runes) == 0 {
			return nil // nothing in it the box takes
		}
	}
	return m.updateReplyArea(msg)
}

// cleanBoxInput is typed or pasted text on its way into the box, cleaned by
// the rules of the send (tmuxdesk.CleanMessage): every CRLF and lone CR is
// one line break (oneBreak), an escape sequence (a colour, a terminal title)
// goes whole, and the other control characters are dropped. Tabs stay (the
// editor makes them spaces).
func cleanBoxInput(runes []rune) []rune {
	runes = oneBreak(runes)
	out := make([]rune, 0, len(runes))
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == 0x1b && i+1 < len(runes) && runes[i+1] == '[': // CSI: to its final byte
			i += 2
			for i < len(runes) && (runes[i] < 0x40 || runes[i] > 0x7e) {
				i++
			}
		case r == 0x1b && i+1 < len(runes) && runes[i+1] == ']': // OSC: to BEL or ESC \
			i += 2
			for i < len(runes) && runes[i] != 0x07 && !(runes[i] == 0x1b && i+1 < len(runes) && runes[i+1] == '\\') {
				i++
			}
			if i < len(runes) && runes[i] == 0x1b {
				i++ // the backslash of ESC \
			}
		case r == '\n' || r == '\t':
			out = append(out, r)
		case unicode.IsControl(r): // a lone ESC, BEL, backspace, C1 ...
		default:
			out = append(out, r)
		}
	}
	return out
}

// updateReplyArea gives msg to the box's editor (at the width it was drawn
// at, so Up and Down move by the rows on screen). Text past the box's limit
// stays in it whole: the box says so and Enter sends nothing (ReplyTooLong).
func (m *State) updateReplyArea(msg tea.Msg) tea.Cmd {
	box := &m.agents.Answer.Reply
	in := box.Input.ready()
	in.SetWidth(ui.ReplyAreaWidth(box.width()))
	if k, ok := msg.(tea.KeyMsg); ok && k.Type == tea.KeyRunes {
		if why := PasteOverLines(in.Value(), k.Runes); why != "" {
			m.host.SetNotice(why)
			return nil
		}
	}
	return ui.UpdateReplyArea(in, msg)
}

// oneBreak makes every CRLF, and every lone CR, of typed or pasted text one
// "\n": a terminal sends a pasted line break as a CR, and the editor would
// make a CRLF two lines.
func oneBreak(runes []rune) []rune {
	out := make([]rune, 0, len(runes))
	for i, r := range runes {
		if r == '\r' {
			if i+1 < len(runes) && runes[i+1] == '\n' {
				continue // the "\n" that follows is the break
			}
			r = '\n'
		}
		out = append(out, r)
	}
	return out
}

// moreLines is "1 more line" or "N more lines".
func moreLines(n int) string {
	if n == 1 {
		return "1 more line"
	}
	return groupDigits(n) + " more lines"
}

func groupDigits(n int) string { return tmuxdesk.GroupDigits(n) }

// ReplyTooLong is the refusal of a message (text, with whatever Arbor puts
// in front of it) that is longer than the program of the agent name takes, ""
// when it fits whole.
func ReplyTooLong(program, name, text string) string {
	e := tmuxdesk.TooLong(program, text)
	if e == nil {
		return ""
	}
	return tooLongSays(e, name)
}

func tooLongSays(e *tmuxdesk.TooLongError, name string) string {
	return e.Sizes() + "; shorten it, or open " + common.CleanLine(name, common.MaxTitleRunes) + " and paste it there"
}

// ReplyTooLongLines are the lines under a box whose message is too long, at
// width columns; nil when it fits whole. prefix is what Arbor puts in front.
func ReplyTooLongLines(program, name, prefix, text string, width int) []string {
	return tooLongLines(tmuxdesk.TooLong(program, prefix+text), name, prefix, width)
}

func tooLongLines(e *tmuxdesk.TooLongError, name, prefix string, width int) []string {
	if e == nil {
		return nil
	}
	said := "Too long, so Enter sends nothing: " + e.Sizes()
	if prefix != "" {
		said += " (with the words Arbor puts in front)"
	}
	said += ". Shorten it, or open " + common.CleanLine(name, 40) + " and paste it there."
	return strings.Split(ansi.Wordwrap(said, max(1, width), ""), "\n")
}

// PasteOverLines says why typed or pasted runes are not put into a box that
// holds value: the editor drops the lines past ui.ReplyBoxLines without a
// word. "" when they fit.
func PasteOverLines(value string, runes []rune) string {
	lines := strings.Count(value, "\n") + 1
	for _, r := range runes {
		if r == '\n' {
			lines++
		}
	}
	if lines <= ui.ReplyBoxLines {
		return ""
	}
	return "Not pasted: the box holds at most " + groupDigits(ui.ReplyBoxLines) + " lines; open the agent and paste it there"
}

// width is the width the box wraps at: the one it was drawn at last, or
// replyWidth before its first draw.
func (b *replyBox) width() int {
	if b.Width > 0 {
		return b.Width
	}
	return replyWidth
}

// replyWidth is the box's width before it is drawn.
const replyWidth = 60

// coldReplyWarning is the one warning a reply gets when the agent's prompt
// cache is probably cold: the reply would re-read the whole
// conversation at full price, and folding the agent or starting fresh is
// cheaper. It is "" when the cache is warm or the size is not known (nothing
// is said rather than a guess).
func (m *State) coldReplyWarning(box *replyBox) string {
	key := ""
	if box.LeadID != "" {
		if s := m.sessionByID(box.LeadID); s != nil {
			key = programs.ClaudeKey(s.ID)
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
	box.Open, box.Gone = false, false
	box.ColdWarned = false
	box.Hold, box.HoldNote = holdNone, ""
	box.Input.ready().Blur()
	box.Input.SetValue("")
	box.Top = 0
}

// ReplyOpen reports whether the reply box has the keyboard.
func (m *State) ReplyOpen() bool { return m.agents.Answer.Reply.Open }

// ReplyLines are the lines that draw the open reply box (nil when it is
// closed), for the right pane of a row that is not a plain agent row: at the
// width it was drawn at last.
func (m *State) ReplyLines() []string {
	return m.ReplyBoxLines(m.agents.Answer.Reply.width())
}

const promptOver64KB = "Prompt over 64 KB: only its start is here"

// ReplyBoxLines draws the open reply box at width columns (nil when it is
// closed): the line that names the agent and the keys, the box's rows (it
// grows with its text to ui.ReplyBoxRows rows, then scrolls), and, once the
// text nears the box's limit, how many characters it has. The box's text
// wraps at this width from now on.
func (m *State) ReplyBoxLines(width int) []string {
	box := &m.agents.Answer.Reply
	if !box.Open {
		return nil
	}
	box.Width = max(1, width)
	// The keys that send and cancel go on the first line, the name cut to
	// leave them room; the rest on the second, short enough for a narrow
	// panel (an 80-column terminal's).
	const sendKeys = " (Enter sends, Esc cancels):"
	room := max(8, min(40, box.Width-utf8.RuneCountInString("Reply to "+sendKeys)-1))
	more := "Ctrl+J or Alt+Enter: new line"
	if !keepsLines(box.Who.Program) {
		more = programs.ByProgram(box.Who.Program).Name + " gets one line (breaks become spaces)"
	}
	lines := []string{"Reply to " + common.CleanLine(box.Who.shownName(), room) + sendKeys, more}
	if box.Gone && !m.boxAgentUnderCursor(box.Who, box.LeadID) {
		lines = []string{"Not sent to " + common.CleanLine(box.Who.shownName(), room) + " (Esc drops it):", goneBoxNote(box.Who)}
	}
	if box.Hold != holdNone { // a message held until the agent is at rest (held.go)
		const holdKeys = " (Enter holds, Esc cancels):"
		name := common.CleanLine(box.Who.shownName(), max(8, min(40, box.Width-utf8.RuneCountInString("Hold for "+holdKeys)-1)))
		note := name + " is working; the message is held and sent when it is at rest"
		switch {
		case box.HoldOwed != nil:
			note = name + ": " + box.HoldNote + ". Ctrl+X throws it away"
		case box.Hold == holdEdit:
			note = "Held: " + firstText(box.HoldNote, "sent when "+name+" is at rest") + ". Ctrl+X drops it"
		case box.HoldID != "":
			note = heldClashWho(m.agents.Answer.Held.mine[box.HoldID]) + " held a message for " + name + " meanwhile; Enter replaces it"
		}
		lines = []string{"Hold for " + name + holdKeys, note, more}
		if box.HoldOwed != nil && box.HoldCut {
			lines = []string{lines[0], note, promptOver64KB, more}
		}
	}
	in := box.Input.ready()
	li := in.LineInfo()
	rows, top, total := ui.RenderReplyBox(ui.ReplyBox{Text: in.Value(), Row: in.Line(), Col: li.StartColumn + li.ColumnOffset, Top: box.Top}, box.Width)
	box.Top = top
	if top > 0 {
		lines = append(lines, "  ↑ "+moreLines(top)+" above")
	}
	lines = append(lines, rows...)
	if below := total - top - len(rows); below > 0 {
		lines = append(lines, "  ↓ "+moreLines(below)+" below")
	}
	if over := tooLongLines(heldTooLong(box.Who.Program, box.Prefix+in.Value(), box.HoldFirst), box.Who.shownName(), box.Prefix, box.Width); over != nil {
		return append(lines, over...)
	}
	n, unit := tmuxdesk.MessageSize(box.Who.Program, box.Prefix+in.Value())-utf8.RuneCountInString(box.Prefix), " characters"
	if box.HoldFirst {
		n, unit = tmuxdesk.FirstMessageSize(in.Value()), " bytes"
	}
	if box.Limit > 0 && n*5 >= box.Limit*4 { // from 80% of the limit
		lines = append(lines, groupDigits(n)+" of "+groupDigits(box.Limit)+unit)
	}
	return lines
}

// UpdateReplyInput gives the box the messages that are not keys: the
// editor's own (a paste from the clipboard), and Shift+Enter where the
// terminal sends it as a key of its own, which starts a new line as Ctrl+J
// does.
func (m *State) UpdateReplyInput(msg tea.Msg) tea.Cmd {
	box := &m.agents.Answer.Reply
	if !box.Open {
		return nil
	}
	if ui.IsShiftEnter(msg) { // Shift+Enter as a key of its own (tmux extended-keys "always")
		return m.replyKey(tea.KeyMsg{Type: tea.KeyCtrlJ})
	}
	return m.updateReplyArea(msg)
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
// fold's summary) goes through here and then through tmuxdesk: the reply box
// (box true: the owner typed it, ReplyDoneMsg.Box) through ReplyMessage, which
// keeps a Claude message's line breaks; the others through Reply, one line, as
// they always have.
func (m *State) sendResolved(t answerTarget, resolve func() (answerTarget, string), text string, box bool) tea.Cmd {
	now, why := resolve()
	if why == "" && !now.Pane.SameAgent(t.Pane) {
		why = "The agent changed; press r again"
	}
	if t.Pane.Start == "" {
		t.Pane.Start = now.Pane.Start
	}
	if why != "" {
		m.giveBack(why, box, false) // the target is not what the box was for: r again
		return nil
	}
	if box {
		if tooLong := ReplyTooLong(t.Program, t.shownName(), text); tooLong != "" {
			m.giveBack("Not sent: "+tooLong, box, true)
			return nil
		}
	}
	a := &m.agents.Answer
	if a.Busy {
		m.giveBack("Still sending the last message", box, true)
		return nil
	}
	a.Busy = true
	a.Gen++
	m.agents.Preview.Question = tmuxdesk.Question{}
	m.agents.Preview.Prompt = tmuxdesk.Prompt{}
	desk, ctx := m.desk, m.agents.Ctx
	lockCtx, stop, claim := ctx, context.CancelFunc(func() {}), new(atomic.Int32)
	stoppable := box && a.Sending != nil
	if stoppable {
		lockCtx, stop = context.WithCancel(ctx)
		a.Wait, a.Inputs = replyWaitState{claim: claim, stop: stop}, m.agents.inputs
	}
	send := desk.Reply
	if box { // the reply box: lines and all, for a Claude agent
		send = desk.ReplyMessage
	}
	ws := m.host.Workspace()
	stopped := ReplyDoneMsg{Name: t.Name, Shown: t.shownName(), Err: context.Canceled, Box: box, Stopped: true}
	var attempt func(first bool) tea.Msg
	attempt = func(first bool) tea.Msg {
		// One window types into agents at a time (the typing lock every
		// Arbor window takes, :close and the nudge too): a second window's
		// reply waits for the first to finish its paste, look and Enter, so
		// two replies never land in one box.
		if ws != nil {
			wait := replyLockWait
			if first && stoppable {
				wait = 0
			}
			lock, err := ws.TypingLockCtx(lockCtx, wait)
			if err != nil && first && stoppable && workspace.IsTypingBusy(err) && claim.Load() == 0 {
				return ReplyWaitingMsg{claim: claim, next: func() tea.Msg { return attempt(false) }}
			}
			defer stop()
			if err != nil {
				if !claim.CompareAndSwap(0, 1) {
					return stopped
				}
				if workspace.IsTypingBusy(err) {
					err = errReplyBusy
				}
				return ReplyDoneMsg{Name: t.Name, Shown: t.shownName(), Err: err, Box: box}
			}
			defer lock.Release()
		} else {
			defer stop()
		}
		if !claim.CompareAndSwap(0, 1) {
			return stopped
		}
		cut, err := send(ctx, t.Pane, t.Program, text)
		return ReplyDoneMsg{Name: t.Name, Shown: t.shownName(), Cut: cut, Limit: replyLimit(t.Program, box), Err: err, Box: box}
	}
	return func() tea.Msg { return attempt(true) }
}

type ReplyWaitingMsg struct {
	claim *atomic.Int32
	next  tea.Cmd
}

const replyWaitingNote = "Your reply waits for another Arbor window to finish typing into an agent; Esc stops it"

func (m *State) ReplyWaitNote() string {
	if m.agents.Answer.Wait.waiting {
		return replyWaitingNote
	}
	return ""
}

// replyLockWait is how long a reply waits for another window's typing.
var replyLockWait = 5 * time.Second

// errReplyBusy is a reply that found another window typing for longer than
// replyLockWait: nothing was typed.
var errReplyBusy = errors.New("another Arbor window is typing into an agent; nothing was typed, try again in a moment")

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
	case AnswerAllSettledMsg: // the offer that followed a numbered answer is settled (answer_all.go)
		return msg.Name, msg.Name != ""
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
			if a.Last.Pane == msg.pane && !errors.Is(msg.Err, tmuxdesk.ErrSendTried) {
				a.Last = lastAnswer{}
			}
			m.host.SetNotice(answerFailure("answer", msg.Err))
			return tea.Batch(m.pollNow(), m.fetchPreview())
		}
		label := common.CleanLine(msg.Label, 60) // "2 Yes, and don't ask again": no command or path
		m.host.SetNotice("Answered " + name + ": " + label)
		m.logAnswer(msg.Name, "answered "+name+": "+label)
		return tea.Batch(m.pollNow(), m.fetchPreview(), m.beginAnswerAll(msg)) // and the others that show the same question?
	case AnswerAllScanMsg:
		return m.handleAnswerAllScan(msg)
	case AnswerAllDoneMsg:
		return m.handleAnswerAllDone(msg)
	case ReplyWaitingMsg:
		if a.Wait.claim != msg.claim || msg.claim.Load() != 0 {
			return nil
		}
		a.Wait.waiting = true
		m.host.SetNotice(replyWaitingNote)
		return msg.next
	case ReplyDoneMsg:
		if msg.Stopped {
			return nil
		}
		a.Busy = false
		quiet := a.Wait.claim == nil || m.agents.inputs == a.Inputs
		a.Wait = replyWaitState{}
		name := common.CleanLine(firstText(msg.Shown, msg.Name), common.MaxTitleRunes)
		if msg.Err != nil {
			if errors.Is(msg.Err, tmuxdesk.ErrLeftInBox) { // pasted, not sent: it is in the agent's box
				a.Sending = nil
				m.host.SetNotice("The message is sitting unsent in " + name + "'s input box; open the agent to send or clear it")
			} else if errors.Is(msg.Err, tmuxdesk.ErrTypedAtShell) || errors.Is(msg.Err, tmuxdesk.ErrEndedWhilePasting) || errors.Is(msg.Err, tmuxdesk.ErrPasteUnknown) {
				m.giveBackGone(atShellFailure(name, msg.Err), ". Your message stays in the box: copy it from there, or Esc drops it", msg.Box, quiet)
			} else if errors.Is(msg.Err, tmuxdesk.ErrPasteTried) { // the paste was cut short: it may be in the agent's box; the text is kept for r
				m.giveBack("The message may be sitting unsent in "+name+"'s input box; look at "+name+" before sending it again", msg.Box, false)
			} else if errors.Is(msg.Err, tmuxdesk.ErrPaneInMode) {
				m.giveBack("Nothing was typed: "+name+"'s pane is in copy mode (press q there)", msg.Box, quiet)
			} else if k := a.Sending; k != nil && k.Who.Replaced && !errors.Is(msg.Err, tmuxdesk.ErrBoxNotEmpty) && !errors.Is(msg.Err, tmuxdesk.ErrBoxHoldsPaste) &&
				!errors.Is(msg.Err, errReplyBusy) && !errors.Is(msg.Err, context.Canceled) {
				m.giveBack(name+" is starting again; nothing was typed", msg.Box, false)
				if a.Kept == k && !m.workerAsks(k.LeadID, k.Prefix) {
					m.host.SetNotice(name + " is starting again; nothing was typed. Your message is kept: press r on " + name + " in a moment, then Enter")
				}
			} else if errors.Is(msg.Err, tmuxdesk.ErrNotAgent) {
				m.giveBackGone(answerFailure("send the reply", msg.Err), ". Your message is back in the box", msg.Box, quiet)
			} else { // nothing was typed: the text goes back into the box
				m.giveBack(answerFailure("send the reply", msg.Err), msg.Box, quiet)
			}
			return tea.Batch(m.pollNow(), m.fetchPreview())
		}
		note := "Replied to " + name
		if msg.Cut {
			note += " (cut to " + groupDigits(firstLimit(msg.Limit)) + " characters)"
		}
		if msg.Box {
			if k := a.Sending; k != nil {
				note += m.moreKept(k.Who, k.LeadID, k.Prefix)
			}
			a.Sending = nil
		}
		m.host.SetNotice(note)
		m.logAnswer(msg.Name, "replied to "+name) // never the text
		return tea.Batch(m.pollNow(), m.fetchPreview())
	case ReplyProbeMsg:
		a.Reply.Probing = false
		if a.Reply.Open {
			return nil
		}
		switch {
		case msg.Err != nil && PaneGone(msg.Err):
			m.host.SetNotice(common.CleanLine(msg.Who.shownName(), 30) + " has ended; nothing was typed")
		case msg.Err != nil:
			m.host.SetNotice(answerFailure("read the screen", msg.Err))
		case !msg.Ready && msg.Reason == tmuxdesk.NotReadyWorking && msg.LeadID == "" && msg.Prefix == "":
			// Working: the box opens to hold the message until it is at rest.
			if !m.boxAgentUnderCursor(msg.Who, "") {
				m.host.SetNotice("The cursor moved; press r again")
				break
			}
			row, _ := m.CursorRow()
			m.openHold(msg.Who, row, holdNew)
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
	limit := replyLimit(msg.Who.Program, true) - utf8.RuneCountInString(msg.Prefix)
	m.agents.Answer.Reply = replyBox{Open: true, Limit: max(1, limit), Who: msg.Who, LeadID: msg.LeadID, Prefix: msg.Prefix}
	m.agents.Answer.Reply.Input.ready() // a new editor, focused
	m.bringBack(msg.Who, msg.LeadID, msg.Prefix)
}

// giveBack is a send of the reply box that typed nothing into the agent:
// the box opens again with its text (the cursor at the end) when reopen is
// true, the agent is still under the cursor and no other box is open;
// otherwise the text is kept for r on that agent (the same tmux session, a
// lead's reply the same question). why goes on the bottom line, with where
// the text is. box false (a reply sent for the owner) only says why.
func (m *State) giveBack(why string, box, reopen bool) {
	a := &m.agents.Answer
	k := a.Sending
	a.Sending = nil
	if !box || k == nil || k.Text == "" {
		m.host.SetNotice(why)
		return
	}
	if reopen && !a.Reply.Open && m.boxAgentUnderCursor(k.Who, k.LeadID) {
		limit := replyLimit(k.Who.Program, true) - utf8.RuneCountInString(k.Prefix)
		a.Reply = replyBox{Open: true, Limit: max(1, limit), Who: k.Who, LeadID: k.LeadID, Prefix: k.Prefix, ColdWarned: k.ColdWarned}
		a.Reply.Input.SetValue(k.Text)
		m.host.SetNotice(why + ". Your message is back in the box")
		return
	}
	a.keep(k)
	m.host.SetNotice(why + ". " + m.keptSays(k))
}

func (m *State) giveBackGone(why, kept string, box, reopen bool) {
	a := &m.agents.Answer
	k := a.Sending
	if !box || k == nil || k.Text == "" {
		m.giveBack(why, box, false)
		return
	}
	if !reopen || a.Reply.Open {
		m.giveBack(why, box, false)
		if !m.listed(k.Who.Name) && k.LeadID == "" {
			name := common.CleanLine(k.Who.shownName(), common.MaxTitleRunes)
			m.host.SetNotice(why + ". " + m.keptSays(k) + " if " + name + " is listed again")
		}
		return
	}
	a.Sending = nil
	limit := replyLimit(k.Who.Program, true) - utf8.RuneCountInString(k.Prefix)
	a.Reply = replyBox{Open: true, Gone: true, Limit: max(1, limit), Who: k.Who, LeadID: k.LeadID, Prefix: k.Prefix, ColdWarned: k.ColdWarned}
	a.Reply.Input.SetValue(k.Text)
	m.host.SetNotice(why + kept)
}

func (m *State) listed(name string) bool {
	for _, row := range m.AgentRows() {
		if row.TmuxName == name {
			return true
		}
	}
	return false
}

func goneBoxNote(who answerTarget) string {
	return common.CleanLine(who.shownName(), common.MaxTitleRunes) + "'s agent is gone, so nothing is sent from here; copy the message, or Esc drops it"
}

func atShellFailure(name string, err error) string {
	if errors.Is(err, tmuxdesk.ErrTypedAtShell) {
		return "The message went onto the shell's prompt in " + name + "'s pane, not to the agent, which ended as it was pasted; clear that line in " + name + "'s pane before pressing Enter there"
	}
	if errors.Is(err, tmuxdesk.ErrPasteUnknown) {
		return "The message may be in " + name + "'s input box or on the shell's line in its pane (Arbor could not tell whether the agent still runs); look at " + name + "'s pane before pressing Enter there"
	}
	return name + "'s agent ended as the message was pasted, so the shell in its pane may have it; look at " + name + "'s pane and clear its prompt line before pressing Enter there"
}

func (m *State) StopWaitingReply() string {
	a := &m.agents.Answer
	w := a.Wait
	if w.claim == nil || !w.claim.CompareAndSwap(0, 2) {
		return ""
	}
	w.stop()
	a.Wait, a.Busy = replyWaitState{}, false
	k := a.Sending
	a.Sending = nil
	if k == nil || k.Text == "" {
		return "Stopped before it was sent"
	}
	a.keep(k)
	return "Stopped before it was sent. " + m.keptSays(k)
}

// firstLimit is a ReplyDoneMsg's limit, MaxReplyRunes when it has none.
func firstLimit(limit int) int {
	if limit > 0 {
		return limit
	}
	return tmuxdesk.MaxReplyRunes
}

// keepsLines reports whether a message to an agent of program keeps its line
// breaks (tmuxdesk.ReplyMessage): Claude Code, OpenCode and Grok Build take
// a paste of several lines; every other program gets one line.
func keepsLines(program string) bool {
	k := programs.ByProgram(program)
	return k.IsClaudeCode() || k.IsOpenCode() || k.IsGrok()
}

// replyLimit is the most characters a reply to an agent of program may have:
// a message of the reply box to a Claude agent may be long and keeps its line
// breaks (tmuxdesk.ReplyMessage); every other reply is one line
// (tmuxdesk.Reply).
func replyLimit(program string, box bool) int {
	if box && keepsLines(program) {
		return tmuxdesk.MaxMessageRunes
	}
	return tmuxdesk.MaxReplyRunes
}

// logAnswer writes one line to the daily log, under the project of the agent
// in the tmux session that was answered.
func (m *State) logAnswer(session, line string) {
	if err := m.host.LogEventIn(m.projectOfName(session), line); err != nil {
		m.host.SetNotice("Could not write the log: " + common.CleanLine(err.Error(), 80))
	}
}

// answerFailure words a failed answer or reply.
func PaneGone(err error) bool {
	return err != nil && strings.Contains(err.Error(), "can't find pane")
}

func answerFailure(what string, err error) string {
	switch {
	case parkedRefusal(err) != "":
		return parkedRefusal(err)
	case errors.Is(err, tmuxdesk.ErrTypedAtShell):
		return "The message went onto the shell's prompt in the agent's pane, not to the agent, which ended as it was pasted; clear that line there before pressing Enter in that pane"
	case errors.Is(err, tmuxdesk.ErrPasteUnknown):
		return "The message may be in the agent's input box or on the shell's line in its pane (Arbor could not tell whether the agent still runs); look at that pane before pressing Enter there"
	case errors.Is(err, tmuxdesk.ErrEndedWhilePasting):
		return "The agent ended as the message was pasted, so the shell in its pane may have it; look at that pane and clear its prompt line before pressing Enter there"
	case errors.Is(err, tmuxdesk.ErrLeftInBox): // before ErrScreenChanged, which it also is
		return "The message is sitting unsent in the agent's input box; open the agent to send or clear it"
	case errors.Is(err, tmuxdesk.ErrScreenChanged):
		return "The screen changed; look again"
	case errors.Is(err, tmuxdesk.ErrBoxHoldsPaste):
		return "Nothing was typed: the agent's input box already holds a pasted text; open the agent and send or clear it"
	case errors.Is(err, tmuxdesk.ErrBoxNotEmpty):
		return "Nothing was typed: the agent's input box already holds text; open the agent and send or clear it"
	case errors.Is(err, errReplyBusy):
		return "Another Arbor window is typing into an agent; nothing was typed, try again in a moment"
	case errors.Is(err, tmuxdesk.ErrOtherInFront):
		return "The program in front in that pane is not the agent Arbor has on record; nothing was typed"
	case errors.Is(err, tmuxdesk.ErrNotAgent):
		return "That pane isn't running the agent any more; nothing was typed"
	case errors.Is(err, tmuxdesk.ErrProcessUnread):
		return "Arbor couldn't check the agent's process just now; nothing was typed, try again in a moment"
	case errors.Is(err, tmuxdesk.ErrSendTried) && errors.Is(err, context.Canceled):
		return "Stopped while the key was being sent, so it may have reached the agent; look at the agent before answering again"
	case errors.Is(err, tmuxdesk.ErrSendTried):
		return "Could not " + what + ": " + common.CleanLine(err.Error(), 100) + "; the key may have reached the agent, so look at it before answering again"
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
// When they do not fit, fitPrompt says what gives way. nil when the cursor's
// agent shows no prompt Arbor can answer (or it is shown beside Arbor, where
// it is answered in its own pane).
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
	width, height = max(1, width), max(1, height)
	above := promptAbove(p, len(p.Above())+1)                  // every line
	tail := d.Answer[max(0, len(d.Answer)-d.AnswerOptions-1):] // the blank, the header, the options
	lines, shown := fitPrompt(above, tail, p.Subject(), width, height)
	m.agents.Answer.Unshown = ""
	if !shown {
		m.agents.Answer.Unshown = p.Block
		lines = ui.WrapText(tooShortForSubject, width)
	}
	return lines[:min(len(lines), height)]
}

// fitPrompt wraps a prompt and its tail (a blank line, a heading and the
// options) to width and fits them in height. When they are too tall each
// option is cut to one line first, then lines above are left out: the first
// ones and the question (the last one) stay longest, and a notice says how
// many are hidden. A prompt with subject lines (its last ones) has them and
// its options whole, or shown is false: there is no room for it.
func fitPrompt(above, tail []string, subject, width, height int) (lines []string, shown bool) {
	start, options := wrapLines(above, width), wrapLines(tail, width)
	if subject == 0 && len(start)+len(options) > height {
		options = nil
		for _, l := range tail {
			options = append(options, ansi.Truncate(l, width, "…"))
		}
	}
	if len(start)+len(options) <= height {
		return append(start, options...), true
	}
	if len(above) == 0 {
		return options[min(2, len(options)-height):], true // the blank and the heading go before an option
	}
	question := wrapLines(above[len(above)-max(1, subject):], width)
	room := height - len(options)
	if room <= len(question) {
		if subject > 0 {
			return nil, false
		}
		question = nil
		options = options[min(2, max(0, 1-room)):] // the blank and the heading go before the notice
		room = max(1, height-len(options))
	}
	start, room = start[:len(start)-len(question)], room-len(question)
	marker := len(hiddenNotice(len(start), width, room)) // the most room the notice takes
	keep := room - marker
	return slices.Concat(start[:keep], hiddenNotice(len(start)-keep, width, marker), question, options), true
}

func wrapLines(lines []string, width int) []string {
	var out []string
	for _, l := range lines {
		out = append(out, ui.WrapText(l, width)...)
	}
	return out
}

// hiddenNotice is hiddenLine wrapped to width, or cut to one line when it
// would take more than room.
func hiddenNotice(n, width, room int) []string {
	if lines := ui.WrapText(hiddenLine(n), width); len(lines) <= room {
		return lines
	}
	return []string{ansi.Truncate(hiddenLine(n), width, "…")}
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
		case refusalFor(rowKind(row), p) != "":
			d.Answer = []string{ui.OneLine(refusalFor(rowKind(row), p))}
			return d
		case p.Answerable() && p.PaneID == t.Pane.PaneID && promptOfProgram(p, rowKind(row)):
			mode := m.modeValid()
			// The question and what it is about, so you can see what you
			// would approve: the tool and the command's start first, the
			// question last, and a line that says so when some are left out.
			// Lines are whole; the pane wraps them.
			d.AnswerSubject = p.Subject()
			d.Answer = append(d.Answer, promptAbove(p, promptLimit(p))...)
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
			if digits, whole := optionDigits(p), "1-"+strconv.Itoa(last); digits != whole && strings.HasSuffix(d.AnswerKeys, whole) {
				d.AnswerKeys = strings.TrimSuffix(d.AnswerKeys, whole) + digits // only the digits that answer
			}
			d.Hint += " " + d.AnswerKeys + "."
			return d
		}
	}
	d.Answer = []string{"r replies to it."}
	if line := m.HeldLine(row); line != "" { // a held message (held.go)
		d.Answer = []string{line, "r changes the held message."}
	}
	return d
}
