package agentsview

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is "answer them all": the same numbered answer for every other
// agent that shows the very same question.
//
// The idea in plain words: a plugin installed mid-session can make a dozen
// agents stop on one identical question. After you answer one of them with A
// and a digit, Arbor looks at the screens of the other agents it may type
// into, in every project, and if some show exactly that question (the same
// kind, the same text, the same options) it asks once: "3 more agents show
// this same question. Answer them all 2 (Turn it on)? y/n". Only y sends, and
// it sends through the same checked path as a single answer
// (tmuxdesk.Desk.AnswerChoice), one agent after another: each screen is read
// again right before its digit, and an agent whose screen changed meanwhile
// is skipped and named in the closing notice. Any other key drops the offer.
//
// Only Claude Code's plain choice dialog is ever offered (a plugin's "Turn on
// the plugin ...?", an agent's own multiple-choice question,
// tmuxdesk.PromptClaudeChoice), and only when the whole dialog is on screen
// (Prompt.Whole) for the agent answered and for every other one. Permission
// prompts (an edit, a command, folder trust, any Yes/No kind) never are,
// whatever the option: one y could approve commands, or write "don't ask
// again" rules, in many repositories at once. A single A and a digit still
// answers every kind.
//
// What is never offered either: an agent whose question differs in any way, another
// machine's agent, an agent Arbor may not type into (the refusals of a single
// answer, answerTargetFor), one shown beside Arbor, and one an autopilot run
// owns. Every screen is read anew for the offer, since only the cursor
// agent's screen is read otherwise.

// answerAll is what answering them all remembers, in memory only.
type answerAll struct {
	// Scanning is true while the other agents' screens are read.
	Scanning bool
	// Gen counts the looks; the result of an older one is dropped.
	Gen int
	// Offer is the question on the bottom line, nil when none is asked.
	Offer *allOffer
	// Running is true while the digits are sent.
	Running bool
	// First is the tmux session the owner answered by hand: the "go to the
	// next agent" setting goes on from it once the offer is settled.
	First string
}

// allOffer is an offer to answer the other agents the same way.
type allOffer struct {
	Digit   int
	Label   string          // the option's words, as the screen shows them
	Prompt  tmuxdesk.Prompt // the question, as the first agent showed it
	First   string          // the name of the agent answered by hand
	Targets []allTarget
	// Scroll is the first line of the list the pane shows; Seen is set once
	// every line of it has been on screen, so y counts (AnswerAllLines).
	Scroll int
	Seen   bool
	rows   int // the list's lines at the last draw
	room   int // how many of them the pane showed
}

// allTarget is one other agent that showed the same question.
type allTarget struct {
	Key       string // its row
	T         answerTarget
	ProjectID string
	Project   string          // its project's name, for the pane
	Prompt    tmuxdesk.Prompt // as read from its own pane (PaneID set)
}

// allSkip is an agent of the offer that was not answered, and why.
type allSkip struct {
	Name string
	Why  string
}

// allAnswered is an agent the run answered.
type allAnswered struct {
	Session string // its tmux session, for the log's project
	Name    string
	Label   string
	Why     string
}

// AnswerAllScanMsg is the result of reading the other agents' screens.
type AnswerAllScanMsg struct {
	gen    int
	digit  int
	prompt tmuxdesk.Prompt
	first  string // the name of the agent answered by hand
	found  []allTarget
}

// AnswerAllDoneMsg is the result of answering them all.
type AnswerAllDoneMsg struct {
	total    int
	answered []allAnswered
	skipped  []allSkip
	maybe    []allAnswered
}

// AnswerAllSettledMsg says the offer that followed the owner's answer to the
// agent in tmux session Name is settled: nothing else showed the question, or
// the offer was answered or dropped. AnswerSent counts it as the end of that
// answer, so the "go to the next agent" setting moves only now.
type AnswerAllSettledMsg struct {
	Name string
	// Also are the tmux sessions the run answered: the "go to the next agent"
	// move skips them too (the poll may not have seen yet that they no longer
	// wait).
	Also []string
	// Ran is set when y sent the answers: the notice is then the run's
	// closing line alone ("Answered 2 of 3; skipped: ..."), even when the
	// "go to the next agent" setting moves the cursor.
	Ran bool
}

// AlsoAnswered is, for the message that settled an offer, the tmux sessions
// answering them all answered; nil for any other message.
func AlsoAnswered(msg tea.Msg) []string {
	if s, ok := msg.(AnswerAllSettledMsg); ok {
		return s.Also
	}
	return nil
}

// sameQuestion reports whether two prompts are the very same question: the
// same kind, the same text (Block) and the same options.
// Only the plain choice dialog counts, and only whole on both sides.
func sameQuestion(a, b tmuxdesk.Prompt) bool {
	return offerable(a) && offerable(b) && a.Block == b.Block && slices.Equal(a.Options, b.Options)
}

// offerable reports whether a question may be offered to several agents at
// once: Claude Code's plain choice dialog, wholly on screen.
func offerable(p tmuxdesk.Prompt) bool {
	return p.Answerable() && p.Kind == tmuxdesk.PromptClaudeChoice && p.Whole
}

// autopilotOwns reports whether an autopilot run (of any window) owns the
// agent of t. A run file that can't be read counts as owning (as for :close).
func (m *State) autopilotOwns(t answerTarget) bool {
	ws := m.host.Workspace()
	if ws == nil {
		return false
	}
	st, err := (autopilot.Store{Home: ws.Home()}).Load()
	if err != nil {
		return true
	}
	return st.Active() && ((t.Pane.PaneID != "" && st.Target.Pane == t.Pane.PaneID) ||
		(t.Pane.Session != "" && workspace.SameAgentName(st.Target.Session, t.Pane.Session)))
}

// allCandidates are the other local agents Arbor may answer, in every
// project: one per pane, never the pane just answered, never another
// machine's, one shown beside Arbor or one an autopilot run owns.
func (m *State) allCandidates(answered string) []allTarget {
	seen := map[string]bool{answered: true}
	var out []allTarget
	for _, r := range m.agentRowsWith(false) {
		if r.Head || r.Header || r.Dim || r.Worker || r.Remote != nil || r.ProjectID == RecentKey || !r.Selectable() || r.TmuxName == "" {
			continue
		}
		t, why := m.answerTargetFor(r)
		if why != "" || t.Program != tmuxdesk.ProgramClaude || seen[t.Pane.PaneID] || m.shownBeside(t.Pane.PaneID) || m.autopilotOwns(t) {
			continue
		}
		seen[t.Pane.PaneID] = true
		out = append(out, allTarget{Key: r.Key, T: t, ProjectID: r.ProjectID, Project: m.allProjectName(r.ProjectID)})
	}
	return out
}

// allProjectName is a project's name for the pane, "Other" for none.
func (m *State) allProjectName(id string) string {
	if id == "" {
		return "Other"
	}
	if n := m.projectNameOf(id); n != "" {
		return n
	}
	return "Other"
}

// beginAnswerAll starts reading the other agents' screens after the owner's
// numbered answer went through. nil when there is nobody to look at.
func (m *State) beginAnswerAll(msg AnswerDoneMsg) tea.Cmd {
	all := &m.agents.Answer.All
	if !offerable(msg.prompt) || msg.prompt.Label(msg.digit) == "" || all.Running || all.Offer != nil || m.desk == nil || !m.desk.Available() {
		return nil
	}
	cands := m.allCandidates(msg.pane)
	if len(cands) == 0 {
		return nil
	}
	all.Gen++
	all.Scanning, all.First = true, msg.Name
	desk, ctx, want := m.desk, m.agents.Ctx, msg.prompt
	if ctx == nil {
		ctx = context.Background()
	}
	scan := AnswerAllScanMsg{gen: all.Gen, digit: msg.digit, prompt: msg.prompt, first: firstText(msg.Shown, msg.Name)}
	return func() tea.Msg {
		for _, c := range cands {
			if ctx.Err() != nil {
				break
			}
			text, err := desk.CapturePaneByID(ctx, c.T.Pane.PaneID, previewLines)
			if err != nil {
				continue
			}
			p := tmuxdesk.ParsePrompt(text)
			p.PaneID = c.T.Pane.PaneID
			if sameQuestion(want, p) {
				c.Prompt = p
				scan.found = append(scan.found, c)
			}
		}
		return scan
	}
}

// settleAll ends what followed the owner's answer: the "go to the next
// agent" setting may move now.
func (m *State) settleAll(also ...string) tea.Cmd {
	all := &m.agents.Answer.All
	name := all.First
	all.First = ""
	if name == "" {
		return nil
	}
	return func() tea.Msg { return AnswerAllSettledMsg{Name: name, Also: also} }
}

// allBlocked reports whether something else has the keys now, so no offer is
// asked: another view, the reply box, A's digit, a question, a key being
// sent. (The shell drops an offer when one of its own panels opens.)
func (m *State) allBlocked() bool {
	a := &m.agents.Answer
	return !m.rowsViewActive() || a.Reply.Open || a.Reply.Probing || a.Mode.On || a.Busy || m.PromptOpen()
}

// handleAnswerAllScan makes the offer when other agents show the question.
func (m *State) handleAnswerAllScan(msg AnswerAllScanMsg) tea.Cmd {
	all := &m.agents.Answer.All
	if msg.gen != all.Gen || !all.Scanning {
		return nil
	}
	all.Scanning = false
	if len(msg.found) == 0 || m.allBlocked() {
		return m.settleAll()
	}
	all.Offer = &allOffer{Digit: msg.digit, Label: msg.prompt.Label(msg.digit), Prompt: msg.prompt, First: msg.first, Targets: msg.found}
	m.host.SetNotice(allOfferNotice(all.Offer))
	return nil
}

// allOfferNotice is the question on the bottom line.
func allOfferNotice(o *allOffer) string {
	n := len(o.Targets)
	label := strconv.Itoa(o.Digit) + " (" + common.CleanLine(o.Label, 60) + ")"
	if n == 1 {
		return "1 more agent shows this same question. Answer it " + label + " too? y/n"
	}
	return strconv.Itoa(n) + " more agents show this same question. Answer them all " + label + "? y/n"
}

// AnswerAllOn reports whether the offer to answer them all waits for y or n.
func (m *State) AnswerAllOn() bool { return m.agents.Answer.All.Offer != nil }

// AnswerAllPending reports whether the owner's last numbered answer is not
// settled yet: the other screens are being read, the offer waits, or the
// other agents are being answered.
func (m *State) AnswerAllPending() bool {
	all := &m.agents.Answer.All
	return all.Scanning || all.Offer != nil || all.Running
}

// DropAnswerAll drops the offer without answering anyone (the shell calls it
// when something else opens), and says so when why is not "".
func (m *State) DropAnswerAll(why string) tea.Cmd {
	all := &m.agents.Answer.All
	if all.Offer == nil {
		return nil
	}
	all.Offer = nil
	if why != "" {
		m.host.SetNotice(why)
	}
	return m.settleAll()
}

// AnswerAllKey takes the key while the offer waits: y answers them all, any
// other key (n, Esc) drops the offer and does nothing else. The bool is false
// when no offer waits.
func (m *State) AnswerAllKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	all := &m.agents.Answer.All
	o := all.Offer
	if o == nil {
		return nil, false
	}
	switch msg.String() {
	case "shift+up", "shift+down":
		return nil, false // they scroll the list (the shell's scrollRight); the offer stays
	case "y":
		if !o.Seen {
			m.host.SetNotice("Scroll to see all " + common.Plural(len(o.Targets), "agent") + " first (Shift+Down), then y; n cancels")
			return nil, true
		}
	}
	all.Offer = nil
	if msg.String() != "y" {
		m.host.SetNotice("Not answered: " + common.Plural(len(o.Targets), "other agent") + " still " + waitWord(len(o.Targets)) + " on that question")
		return m.settleAll(), true
	}
	return m.runAnswerAll(o), true
}

// waitWord is "waits" for one, "wait" for more.
func waitWord(n int) string {
	if n == 1 {
		return "waits"
	}
	return "wait"
}

// runAnswerAll is y: every agent of the offer is worked out again from the
// current poll (it must still be the same pane, one Arbor may type into, not
// shown beside Arbor, not owned by an autopilot run), then answered through
// AnswerChoice one after another, off the Update loop.
func (m *State) runAnswerAll(o *allOffer) tea.Cmd {
	a := &m.agents.Answer
	if a.Busy {
		m.host.SetNotice("Still sending the last key; nothing more was answered")
		return m.settleAll()
	}
	rows := map[string]Row{}
	for _, r := range m.agentRowsWith(false) {
		if r.Key != "" && r.Remote == nil {
			rows[r.Key] = r
		}
	}
	var ready []allTarget
	var skipped []allSkip
	for _, c := range o.Targets {
		name := c.T.shownName()
		row, ok := rows[c.Key]
		if !ok {
			skipped = append(skipped, allSkip{name, "it is gone"})
			continue
		}
		t, why := m.answerTargetFor(row)
		switch {
		case why != "":
			skipped = append(skipped, allSkip{name, lowerFirst(why)})
		case !t.Pane.SameAgent(c.T.Pane):
			skipped = append(skipped, allSkip{name, "it is in another pane now"})
		case m.shownBeside(t.Pane.PaneID):
			skipped = append(skipped, allSkip{name, "it is open beside Arbor"})
		case m.autopilotOwns(t):
			skipped = append(skipped, allSkip{name, "an autopilot run owns it"})
		default:
			if c.T.Pane.Start != "" {
				t.Pane.Start = c.T.Pane.Start
			}
			c.T = t
			ready = append(ready, c)
		}
	}
	a.Busy, a.All.Running = true, true
	a.Gen++ // reads that began before this are old
	m.agents.Preview.Question = tmuxdesk.Question{}
	m.agents.Preview.Prompt = tmuxdesk.Prompt{}
	m.host.SetNotice("Answering " + common.Plural(len(ready), "agent") + " " + strconv.Itoa(o.Digit) + ", one after another...")
	desk, ctx, digit, total := m.desk, m.agents.Ctx, o.Digit, len(o.Targets)
	if ctx == nil {
		ctx = context.Background()
	}
	return func() tea.Msg {
		done := AnswerAllDoneMsg{total: total, skipped: skipped}
		for _, c := range ready {
			name := c.T.shownName()
			if ctx.Err() != nil {
				done.skipped = append(done.skipped, allSkip{name, "Arbor stopped first"})
				continue
			}
			label, err := desk.AnswerChoice(ctx, c.T.Pane, c.Prompt, digit)
			if errors.Is(err, tmuxdesk.ErrSendTried) {
				done.maybe = append(done.maybe, allAnswered{Session: c.T.Name, Name: name, Label: c.Prompt.ShortLabel(digit), Why: allMaybeWhy(err)})
				continue
			}
			if err != nil {
				done.skipped = append(done.skipped, allSkip{name, allFailure(err)})
				continue
			}
			done.answered = append(done.answered, allAnswered{Session: c.T.Name, Name: name, Label: label})
		}
		return done
	}
}

func allMaybeWhy(err error) string {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "Arbor stopped as its key was being sent"
	}
	return "its key was being sent when this went wrong: " + common.CleanLine(err.Error(), 60)
}

// allFailure words why one agent of the run was not answered.
func allFailure(err error) string {
	switch {
	case errors.Is(err, tmuxdesk.ErrScreenChanged):
		return "its screen changed"
	case errors.Is(err, tmuxdesk.ErrStoppedInFront):
		return "it is stopped and reads nothing until it is continued"
	case errors.Is(err, tmuxdesk.ErrOtherInFront):
		return "the program in front in its pane is not the agent Arbor has on record"
	case errors.Is(err, tmuxdesk.ErrNotAgent):
		return "its pane isn't running the agent any more"
	case errors.Is(err, tmuxdesk.ErrProcessUnread):
		return "Arbor couldn't check its process just now"
	case errors.Is(err, tmuxdesk.ErrAgentView):
		return "its pane shows Claude Code's list of agents"
	case errors.Is(err, tmuxdesk.ErrOtherOnPane):
		return "its pane may not show its conversation"
	case errors.Is(err, tmuxdesk.ErrArrowSent):
		return common.CleanLine(err.Error(), 200)
	case errors.Is(err, context.Canceled):
		return "Arbor stopped first"
	}
	return common.CleanLine(err.Error(), 60)
}

// lowerFirst puts a refusal's first letter in lower case, for a list.
func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// handleAnswerAllDone says how the run went and logs each answer.
func (m *State) handleAnswerAllDone(msg AnswerAllDoneMsg) tea.Cmd {
	a := &m.agents.Answer
	a.Busy, a.All.Running = false, false
	for _, d := range msg.answered {
		name := common.CleanLine(d.Name, common.MaxTitleRunes)
		m.logAnswer(d.Session, "answered "+name+": "+common.CleanLine(d.Label, 60)+" (the same question as another agent)")
	}
	for _, d := range msg.maybe {
		name := common.CleanLine(d.Name, common.MaxTitleRunes)
		m.logAnswer(d.Session, "may have answered "+name+": "+common.CleanLine(d.Label, 60)+" ("+d.Why+")")
	}
	m.host.SetNotice(allDoneNotice(msg))
	var also []string
	for _, d := range msg.answered {
		also = append(also, d.Session)
	}
	settle := m.settleAll(also...)
	if inner := settle; inner != nil {
		settle = func() tea.Msg {
			msg := inner().(AnswerAllSettledMsg)
			msg.Ran = true
			return msg
		}
	}
	return tea.Batch(m.pollNow(), m.fetchPreview(), settle)
}

// allDoneNotice is "Answered K of N (names): answer; skipped: names (why)".
func allDoneNotice(msg AnswerAllDoneMsg) string {
	s := "Answered " + strconv.Itoa(len(msg.answered)) + " of " + strconv.Itoa(msg.total)
	if len(msg.answered) > 0 {
		names := make([]string, 0, 3)
		for _, d := range msg.answered[:min(3, len(msg.answered))] {
			names = append(names, common.CleanLine(d.Name, common.MaxTitleRunes))
		}
		list := strings.Join(names, ", ")
		if extra := len(msg.answered) - 3; extra > 0 {
			list += " and " + strconv.Itoa(extra) + " more"
		}
		s += " (" + list + ")"
		if label := common.CleanLine(msg.answered[0].Label, 60); label != "" {
			s += ": " + label
		}
	}
	if len(msg.maybe) > 0 {
		parts := make([]string, 0, len(msg.maybe))
		for _, d := range msg.maybe {
			parts = append(parts, common.CleanLine(d.Name, common.MaxTitleRunes)+" ("+d.Why+")")
		}
		s += "; may have answered: " + strings.Join(parts, ", ") + ", look before answering again"
	}
	if len(msg.skipped) == 0 {
		return s
	}
	parts := make([]string, 0, len(msg.skipped))
	for _, k := range msg.skipped {
		parts = append(parts, common.CleanLine(k.Name, common.MaxTitleRunes)+" ("+k.Why+")")
	}
	return s + "; skipped: " + strings.Join(parts, ", ")
}

// AnswerAllLines draws the offer for the right pane (the one screen's panel):
// the question, the answer, and the agents it would go to with their
// projects, like the :restart pane. nil when no offer waits. A list taller
// than the pane is shown from Scroll on, with a line saying what is not
// shown; y counts only once every line has been on screen (Seen), so nobody
// is answered whose name the owner never saw.
func (m *State) AnswerAllLines(width, height int) []string {
	o := m.agents.Answer.All.Offer
	if o == nil {
		return nil
	}
	width = max(1, width)
	wrap := func(s string) []string { return ui.WrapText(s, width) }
	var body []string
	body = append(body, wrap(allOfferNotice(o))...)
	body = append(body, "")
	body = append(body, wrap("They show the question you just answered for "+common.CleanLine(o.First, common.MaxTitleRunes)+":")...)
	for _, l := range promptAbove(o.Prompt, 4) {
		body = append(body, wrap("  "+l)...)
	}
	body = append(body, wrap("Answer: "+strconv.Itoa(o.Digit)+"  "+common.CleanLine(o.Label, maxPromptRunes))...)
	body = append(body, "")
	body = append(body, wrap("Will answer, one after another (each screen is read again first; a changed one is skipped):")...)
	for _, t := range o.Targets {
		body = append(body, wrap("  "+common.CleanLine(t.T.shownName(), 40)+" ("+common.CleanLine(t.Project, 30)+")")...)
	}
	tail := []string{"", "y answers them all   n cancels"}
	if len(body)+len(tail) <= height {
		o.Scroll, o.rows, o.room, o.Seen = 0, len(body), len(body), true
		return append(body, tail...)
	}
	room := max(1, height-len(tail)-1) // one line says what is not shown
	o.Scroll = min(max(0, o.Scroll), len(body)-room)
	o.rows, o.room = len(body), room
	end := o.Scroll + room
	if end >= len(body) {
		o.Seen = true
	}
	out := append([]string{}, body[o.Scroll:end]...)
	marker := "… " + common.Plural(len(body)-end, "more line") + " below: Shift+Down scrolls"
	if end >= len(body) {
		marker = "… " + common.Plural(o.Scroll, "line") + " above: Shift+Up scrolls"
	}
	out = append(out, wrap(marker)[0])
	if !o.Seen {
		tail[1] = "Shift+Down shows the rest; y counts once all were shown   n cancels"
	}
	return append(out, tail...)
}

// ScrollAnswerAll scrolls the offer's list by lines (negative is up).
func (m *State) ScrollAnswerAll(lines int) {
	o := m.agents.Answer.All.Offer
	if o == nil {
		return
	}
	o.Scroll = min(max(0, o.Scroll+lines), max(0, o.rows-o.room))
}
