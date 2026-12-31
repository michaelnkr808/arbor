package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type remoteMode int

const (
	remoteNone remoteMode = iota
	remoteReply
	remoteAnswer
	remoteClose
	remoteStart
)

type remoteActFields struct {
	remote remoteActState
}

type remoteActState struct {
	mode    remoteMode
	busy    bool
	machine string
	key     string
	id      string
	pane    string
	name    string
	program string
	input   textarea.Model
	made    bool
	top     int
	width   int
	prompt  machines.ActResult
	picker  remotePicker
	whole   bool
	cut     bool
	busyAct string
	// sending is the reply on its way; drafts are the replies that did not
	// go through, one for each agent, until they do. back says that the open
	// box holds such a draft, maybe that it may have arrived already.
	sending     *remoteDraft
	drafts      []remoteDraft
	back, maybe bool
	who         remoteAgent
}

// remoteAgent is one agent on another computer: that computer, its project
// there, its id, and the identity that computer gives an agent whose id
// changes with /clear or /resume ("" for none; machines.Row.Ident).
type remoteAgent struct {
	machine, project, id, ident string
}

func (a remoteAgent) same(b remoteAgent) bool {
	return a.machine == b.machine && a.project == b.project && (a.id == b.id || a.ident != "" && a.ident == b.ident)
}

// remoteDraft is a reply that did not go through. said is the notice that is
// followed by "press r ..." for as long as this draft is kept (withRemoteHint).
type remoteDraft struct {
	who              remoteAgent
	name, text, said string
	maybe            bool
}

type remoteActDoneMsg struct {
	machine, name, act string
	res                machines.ActResult
	err                error
	older              bool
}

var remoteActRun = func(ctx context.Context, m machines.Machine, req machines.ActRequest) (machines.ActResult, error) {
	return machines.Act(ctx, m, req, machines.Config{})
}

func (s *remoteActState) open() bool { return s.mode != remoteNone }

func (s *remoteActState) QuestionOpen() bool {
	return s.mode == remoteClose || s.mode == remoteAnswer || s.mode == remoteStart
}

func (s *remoteActState) area() *textarea.Model {
	if !s.made {
		s.input, s.made = ui.NewReplyArea(), true
		s.input.Focus()
	}
	return &s.input
}

func (s *remoteActState) shut() {
	s.mode, s.top, s.prompt, s.picker = remoteNone, 0, machines.ActResult{}, remotePicker{}
	s.back, s.maybe, s.whole, s.cut = false, false, false, false
	if s.made {
		s.input.SetValue("")
	}
}

func remoteAgentRow(row agentsview.Row) bool {
	r := row.Remote
	return r != nil && r.ID != "" && machines.ValidPane(r.Pane) && !r.Heading && !r.CrewWorker && !r.Terminal && r.Fold == "" && !row.Head
}

func (m *Model) remoteName(row agentsview.Row) string {
	name := row.Name
	if name == "" {
		name = row.Remote.ID
	}
	return common.CleanLine(name, 40)
}

func (m *Model) remoteMachine(name string) (machines.Machine, string) {
	st, ok := m.agents.RemoteStatus(name)
	switch {
	case !ok:
		return machines.Machine{}, common.CleanLine(name, 30) + " is not one of the saved machines any more"
	case st.Phase != machines.Connected:
		return machines.Machine{}, common.CleanLine(name, 30) + " is not connected (" + st.Words() + "), so nothing was sent"
	}
	return st.Machine, ""
}

func (m *Model) remoteActKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if m.rowGuardPasses(msg.String()) || msg.Paste || msg.Alt {
		return nil, false
	}
	key := msg.String()
	if key != "r" && key != "A" && key != "c" {
		return nil, false
	}
	row, ok := m.agents.CursorRow()
	if key == "c" && ok && remoteStartRow(row) {
		return m.remoteStartAsk(row), true
	}
	if key == "c" || !ok {
		return nil, false
	}
	if why := agentsview.RemotePaneUnsent(row); why != "" {
		m.notice = why
		return nil, true
	}
	if !remoteAgentRow(row) {
		return nil, false
	}
	return m.remoteActStart(row, key), true
}

func (m *Model) remoteInboxKey(rowKey, key string) tea.Cmd {
	for _, row := range m.agents.InboxRows() {
		if row.Key != rowKey {
			continue
		}
		if why := agentsview.RemotePaneUnsent(row); why != "" {
			m.notice = why
			return nil
		}
		if remoteAgentRow(row) {
			return m.remoteActStart(row, key)
		}
	}
	m.notice = "That agent is not on the list any more"
	return nil
}

func (m *Model) remoteActStart(row agentsview.Row, key string) tea.Cmd {
	if m.remote.busy {
		m.notice = "Still waiting for " + common.CleanLine(row.Remote.Machine, 30) + "'s answer"
		return nil
	}
	kind := programs.ByRuntime(row.Runtime)
	_, why := kind.May(programs.Reply)
	if key != "r" {
		why = agentsview.NoDigits(kind)
	}
	if why != "" {
		m.notice = why
		return nil
	}
	mach, why := m.remoteMachine(row.Remote.Machine)
	if why != "" {
		m.notice = why
		return nil
	}
	m.remote.machine, m.remote.id, m.remote.pane, m.remote.name, m.remote.key = row.Remote.Machine, row.Remote.ID, row.Remote.Pane, m.remoteName(row), row.Key
	m.remote.program = kind.Program
	if key == "r" {
		m.remote.shut()
		m.remote.mode = remoteReply
		m.remote.area().Focus()
		m.remote.who = remoteAgent{machine: row.Remote.Machine, project: row.Remote.Project, id: row.Remote.ID, ident: row.Remote.Ident}
		m.notice = m.fileGoneDrafts(row.Remote.Machine)
		if d := m.remote.draftOf(m.remote.who); d != nil {
			d.who, d.name = m.remote.who, m.remote.name
			m.remote.back, m.remote.maybe = true, d.maybe
			m.remote.area().SetValue(d.text)
			m.notice = strings.TrimPrefix(m.notice+". Your reply is back in the box", ". ")
		}
		return nil
	}
	m.notice = "Asking " + common.CleanLine(mach.Name, 30) + " for " + m.remote.name + "'s question…"
	return m.remoteSend(mach, machines.ActRequest{Act: machines.ActPrompt, Subject: true})
}

func (m *Model) remoteCloseAsk(row agentsview.Row) {
	if why := agentsview.RemotePaneUnsent(row); why != "" {
		m.notice = why
		return
	}
	if !remoteAgentRow(row) {
		m.notice = "Put the cursor on one of " + common.CleanLine(row.Remote.Machine, 30) + "'s agents to close it there"
		return
	}
	if ok, why := programs.ByRuntime(row.Runtime).May(programs.Close); !ok {
		m.notice = why
		return
	}
	if m.remote.busy {
		m.notice = "Still waiting for " + common.CleanLine(row.Remote.Machine, 30) + "'s answer"
		return
	}
	if _, why := m.remoteMachine(row.Remote.Machine); why != "" {
		m.notice = why
		return
	}
	m.remote.shut()
	m.remote.mode = remoteClose
	m.remote.machine, m.remote.id, m.remote.pane, m.remote.name, m.remote.key = row.Remote.Machine, row.Remote.ID, row.Remote.Pane, m.remoteName(row), row.Key
}

func (m *Model) remoteSend(mach machines.Machine, req machines.ActRequest) tea.Cmd {
	req.Version, req.ID, req.Pane = machines.ActVersion, m.remote.id, m.remote.pane
	m.remote.busy, m.remote.busyAct = true, req.Act
	name, act := m.remote.name, req.Act
	return func() tea.Msg {
		res, err := remoteActRun(context.Background(), mach, req)
		return remoteActDoneMsg{machine: mach.Name, name: name, act: act, res: res, err: err, older: err == nil && machines.OlderFarSide(req, res)}
	}
}

func (m *Model) remoteBoxKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	s := &m.remote
	if !s.open() && s.busy && s.busyAct == machines.ActStart && msg.String() == "enter" && !m.rowGuardPasses("enter") {
		m.notice = "Still waiting for " + common.CleanLine(s.machine, 30) + "'s answer to the start"
		return nil, true
	}
	if !s.open() || m.lineOverQuestion() || s.QuestionOpen() && msg.String() == ":" {
		return nil, false
	}
	switch s.mode {
	case remoteReply:
		return m.remoteReplyKey(msg), true
	case remoteAnswer:
		return m.remoteAnswerKey(msg), true
	case remoteStart:
		return m.remoteStartKey(msg), true
	case remoteClose:
		if msg.String() == "y" && !msg.Paste {
			mach, why := m.remoteMachine(s.machine)
			if why != "" {
				s.shut()
				m.notice = "Not closed: " + why
				return nil, true
			}
			s.shut()
			m.notice = "Asking " + common.CleanLine(mach.Name, 30) + " to close " + s.name + "…"
			return m.remoteSend(mach, machines.ActRequest{Act: machines.ActClose}), true
		}
		s.shut()
		m.notice = "Not closed"
		return nil, true
	case remoteNone:
	}
	return nil, false
}

func (m *Model) remoteReplyKey(msg tea.KeyMsg) tea.Cmd {
	s := &m.remote
	in := s.area()
	switch {
	case msg.String() == "esc":
		text, d := strings.TrimSpace(in.Value()), s.boxDraft()
		s.shut()
		if text != "" {
			m.notice = "Nothing sent"
		}
		if d.text != "" {
			m.notice = "Nothing sent to " + d.name
			d.said = m.notice
			s.keep(d)
		} else {
			s.forget(d)
		}
		return nil
	case msg.Type == tea.KeyEnter && !msg.Paste && !msg.Alt:
		text := strings.TrimSpace(in.Value())
		if text == "" {
			s.forget(s.boxDraft())
			s.shut()
			m.notice = "Nothing sent: the box was empty"
			return nil
		}
		if why := agentsview.ReplyTooLong(s.program, s.name, text); why != "" {
			m.notice = "Not sent: " + why
			return nil
		}
		if len(text) > machines.MaxActText {
			m.notice = "The reply is too long to send to another computer"
			return nil
		}
		if s.busy {
			m.notice = "Still waiting for " + common.CleanLine(s.machine, 30) + "'s answer"
			return nil
		}
		mach, why := m.remoteMachine(s.machine)
		if why != "" {
			m.notice = why
			return nil
		}
		s.sending = &remoteDraft{who: s.who, name: s.name, text: text, maybe: s.maybe}
		s.shut()
		m.notice = "Sending to " + s.name + " on " + common.CleanLine(mach.Name, 30) + "…"
		return m.remoteSend(mach, machines.ActRequest{Act: machines.ActReply, Text: text})
	case msg.Type == tea.KeyRunes:
		msg.Runes = remoteClean(msg.Runes)
		if len(msg.Runes) == 0 {
			return nil
		}
		if why := agentsview.PasteOverLines(in.Value(), msg.Runes); why != "" {
			m.notice = why
			return nil
		}
	}
	in.SetWidth(ui.ReplyAreaWidth(max(1, s.width)))
	return ui.UpdateReplyArea(in, msg)
}

func remoteClean(runes []rune) []rune {
	out := make([]rune, 0, len(runes))
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\r':
			if i+1 < len(runes) && runes[i+1] == '\n' {
				continue
			}
			out = append(out, '\n')
		case r == 0x1b && i+1 < len(runes) && runes[i+1] == '[':
			i += 2
			for i < len(runes) && (runes[i] < 0x40 || runes[i] > 0x7e) {
				i++
			}
		case r == '\n' || r == '\t':
			out = append(out, r)
		case unicode.IsControl(r):
		default:
			out = append(out, r)
		}
	}
	return out
}

func (m *Model) remoteAnswerKey(msg tea.KeyMsg) tea.Cmd {
	s := &m.remote
	key := msg.String()
	if key == "esc" {
		s.shut()
		m.notice = "Nothing chosen"
		return nil
	}
	n := 0
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' && !msg.Paste {
		n = int(key[0] - '0')
	}
	known := false
	for _, o := range s.prompt.Options {
		known = known || o.Number == n
	}
	if !known {
		m.notice = "Press the number of an option, or Esc"
		return nil
	}
	if !s.whole {
		m.notice = s.notWhole()
		return nil
	}
	mach, why := m.remoteMachine(s.machine)
	if why != "" {
		s.shut()
		m.notice = "Nothing chosen: " + why
		return nil
	}
	block := s.prompt.Block
	s.shut()
	m.notice = "Answering " + s.name + " on " + common.CleanLine(mach.Name, 30) + "…"
	return m.remoteSend(mach, machines.ActRequest{Act: machines.ActAnswer, Choice: n, Block: block, Subject: true})
}

func (m *Model) remoteActDone(msg remoteActDoneMsg) tea.Cmd {
	s := &m.remote
	s.busy = false
	where := common.CleanLine(msg.machine, 30)
	if msg.act == machines.ActReply {
		m.remoteReplyDone(msg, where)
		return nil
	}
	if msg.err != nil && remoteMayHaveArrived(msg) {
		if lost := remoteLostWords(msg, where); lost != "" {
			m.notice = lost
			return nil
		}
	}
	if msg.err != nil {
		lead := map[string]string{
			machines.ActPrompt:  "Couldn't read " + msg.name + "'s question on " + where,
			machines.ActAnswer:  "Nothing chosen for " + msg.name + " on " + where,
			machines.ActClose:   "Not closed: " + msg.name + " on " + where,
			machines.ActChoices: "Couldn't ask " + where + " what can start in " + msg.name,
			machines.ActStart:   "Not started in " + msg.name + " on " + where,
		}[msg.act]
		m.notice = lead + ": " + common.CleanLine(msg.err.Error(), 200)
		return nil
	}
	if msg.older {
		m.notice = "Update Arbor there: " + where + "'s Arbor can't start agents from here yet"
		return nil
	}
	if msg.act == machines.ActChoices && msg.res.Done && msg.res.Start != nil {
		return m.remoteStartOpen(where, msg.res.Start)
	}
	if msg.act == machines.ActPrompt && msg.res.Done && len(msg.res.Options) > 0 {
		if !m.remoteStillPicked() {
			m.notice = msg.name + "'s question on " + where + " came after the cursor moved; press A again"
			return nil
		}
		s.shut()
		s.mode, s.prompt, s.cut = remoteAnswer, msg.res, msg.res.MayBeCut()
		if s.prompt.Subject == 0 {
			lines, whole := tmuxdesk.WholeQuestion(s.prompt.Block, s.prompt.Above)
			s.prompt.Above, s.prompt.Subject, s.cut = lines, len(lines), s.cut || !whole
		}
		m.notice = ""
		return nil
	}
	m.notice = "On " + where + ": " + common.CleanLine(msg.res.Said, 200)
	return nil
}

// remoteReplyDone ends the send of a reply to another computer. One that did
// not go through is kept as that agent's draft for the next r there; the box
// never opens by itself, so it takes no key meant for something else.
func (m *Model) remoteReplyDone(msg remoteActDoneMsg, where string) {
	s := &m.remote
	d := s.sending
	s.sending = nil
	if msg.err == nil && msg.res.Done {
		if d != nil {
			s.forget(*d)
		}
		m.notice = "On " + where + ": " + common.CleanLine(msg.res.Said, 200)
		return
	}
	maybe := remoteMayHaveArrived(msg)
	switch {
	case msg.err != nil && maybe:
		m.notice = remoteLostWords(msg, where)
	case msg.err != nil:
		m.notice = "Not sent to " + msg.name + " on " + where + ": " + common.CleanLine(msg.err.Error(), 200)
	case maybe:
		_, why, _ := strings.Cut(msg.res.Said, ": ")
		m.notice = "On " + where + ": your reply to " + msg.name + " may have arrived (" + common.CleanLine(why, 160) + "). Look at " + msg.name + " before sending it again"
	default:
		m.notice = "On " + where + ": " + common.CleanLine(msg.res.Said, 200)
	}
	if d == nil {
		return
	}
	d.maybe, d.said = d.maybe || maybe, m.notice
	s.keep(*d)
}

func remoteLostWords(msg remoteActDoneMsg, where string) string {
	var happened, look string
	switch msg.act {
	case machines.ActReply:
		happened, look = "your reply to "+msg.name+" may have arrived", msg.name+" before sending it again"
	case machines.ActAnswer:
		happened, look = "your answer to "+msg.name+" may have arrived", msg.name+" before answering it again"
	case machines.ActClose:
		happened, look = msg.name+" may be closing there", msg.name+" before closing it again"
	case machines.ActStart:
		happened, look = "the agent you asked for in "+msg.name+" may have started there", msg.name+"'s agents there before starting another"
	default:
		return ""
	}
	return "No answer from " + where + ": " + happened + " (" + common.CleanLine(msg.err.Error(), 160) + "). Look at " + look
}

// remoteMayHaveArrived reports whether a request that did not go through may
// still have been carried out there: a connection that was made, or may have
// been, gave no answer, or the other side says so. An older Arbor there doesn't say, and then only a refusal
// known to come before anything is typed counts as not sent.
func remoteMayHaveArrived(msg remoteActDoneMsg) bool {
	var ae *machines.ActError
	switch {
	case errors.As(msg.err, &ae):
		return ae.Phase == machines.Unreachable && !ae.NeverConnected
	case msg.err != nil:
		return false
	case msg.res.Arrived != "":
		return msg.res.Arrived != machines.ActArrivedNo
	case !strings.HasPrefix(msg.res.Said, "nothing sent to "):
		return false
	}
	_, why, _ := strings.Cut(msg.res.Said, ": ")
	for _, e := range []error{tmuxdesk.ErrBoxNotEmpty, tmuxdesk.ErrBoxHoldsPaste, tmuxdesk.ErrScreenChanged, tmuxdesk.ErrNotAgent, tmuxdesk.ErrPaneInMode, tmuxdesk.ErrProcessUnread} {
		if known, _, _ := strings.Cut(e.Error(), ";"); strings.HasPrefix(why, known) {
			return false
		}
	}
	return !strings.HasPrefix(why, "the reply ")
}

// boxDraft is the open box as the draft it was opened from, without text when
// it was opened empty.
func (s *remoteActState) boxDraft() remoteDraft {
	d := remoteDraft{who: s.who, name: s.name, maybe: s.maybe}
	if s.back {
		d.text = strings.TrimSpace(s.area().Value())
	}
	return d
}

func (s *remoteActState) forget(d remoteDraft) {
	s.drafts = slices.DeleteFunc(s.drafts, func(x remoteDraft) bool { return x.who.same(d.who) })
}

func (s *remoteActState) keep(d remoteDraft) {
	s.forget(d)
	s.drafts = append(s.drafts, d)
}

func (s *remoteActState) draftOf(who remoteAgent) *remoteDraft {
	for i := range s.drafts {
		if s.drafts[i].who.same(who) {
			return &s.drafts[i]
		}
	}
	return nil
}

// fileGoneDrafts takes the drafts of agents that computer does not list any
// more out of the way: no other agent is offered one, so each text goes to a
// file (workspace.KeepUndelivered), and the notice returned names it.
func (m *Model) fileGoneDrafts(machine string) string {
	if _, ok := m.agents.RemoteStatus(machine); !ok {
		return ""
	}
	return strings.Join(m.fileDrafts(func(d remoteDraft) bool { return d.who.machine == machine }), ". ")
}

func (m *Model) draftGone(d remoteDraft) bool {
	st, ok := m.agents.RemoteStatus(d.who.machine)
	if !ok || st.Snap == nil {
		return !ok
	}
	return !slices.ContainsFunc(st.Snap.Rows, func(r machines.Row) bool {
		return d.who.same(remoteAgent{machine: d.who.machine, project: r.Project, id: r.ID, ident: r.Ident})
	})
}

func (m *Model) fileDrafts(which func(remoteDraft) bool) []string {
	var said []string
	for _, d := range slices.Clone(m.remote.drafts) {
		if !which(d) || !m.draftGone(d) {
			continue
		}
		machine := d.who.machine
		note := "The agent " + d.name + " your kept reply was for is not listed on " + common.CleanLine(machine, 30) + " any more"
		path, err := m.ws.KeepUndelivered(workspace.NewHeldID(), "you", d.name+" on "+machine, d.text, m.oneNow())
		if err != nil {
			said = append(said, note+"; the reply can't be written to a file ("+common.CleanLine(err.Error(), 100)+"), so it is still kept")
			continue
		}
		if d.maybe {
			note += " (it may have arrived)"
		}
		said = append(said, note+"; its text is in "+path)
		m.remote.forget(d)
	}
	return said
}

// withRemoteHint is the notice msg, followed by how to get a kept reply back
// when it is what was said about one; the notice is shortened when both would
// not fit in rows rows.
func (m *Model) withRemoteHint(msg string, rows int) string {
	i := slices.IndexFunc(m.remote.drafts, func(d remoteDraft) bool { return d.said != "" && d.said == msg })
	if i < 0 {
		return msg
	}
	hint := "Your reply is kept: press r on " + m.remote.drafts[i].name + " to get it back"
	room := rows*max(1, m.width-10) - ansi.StringWidth(hint) - 2
	return strings.TrimSuffix(ansi.Truncate(msg, max(10, room), "…"), ".") + ". " + hint
}

func (m *Model) remoteStillPicked() bool {
	if !m.oneShowing() || m.oneOverlayOpen() && m.one.overlay != ovPipeline {
		return false
	}
	if m.inboxShowing() {
		it, ok := m.inbox.Selected(m.inboxItems())
		return ok && it.RowKey == m.remote.key
	}
	row, ok := m.agents.CursorRow()
	return ok && row.Key == m.remote.key
}

func (m *Model) remoteTitle() string {
	switch m.remote.mode {
	case remoteAnswer:
		return "answer"
	case remoteClose:
		return "close"
	case remoteStart:
		return "start"
	case remoteReply, remoteNone:
	}
	return "reply"
}

const (
	remoteTooShort = "No room to show what the agent wants to do: make this pane taller, or press Esc, then Enter, and answer in its pane"
	remoteCut      = "Arbor there is older and may not have sent all of what the agent wants to do, so no number is taken: update Arbor there, or until then press Esc, then Enter, and answer in its pane"
)

func (s *remoteActState) notWhole() string {
	if s.cut {
		return remoteCut
	}
	return remoteTooShort
}

func (m *Model) remotePanelLines(width, height int) []string {
	s := &m.remote
	if s.mode != remoteAnswer {
		return m.remoteLines(width)
	}
	asks := common.CleanLine(s.name, max(8, min(40, width-30))) + " on " + common.CleanLine(s.machine, 20) + " asks"
	head := ui.WrapText(asks+" (a digit answers, Esc cancels):", width)
	lines, whole := agentsview.FitQuestion(s.prompt.Above, s.optionLines(), width, height-len(head))
	s.whole = whole && !s.cut && len(head)+len(lines) <= height
	if !s.whole {
		return append(ui.WrapText(asks+":", width), ui.WrapText(s.notWhole(), width)...)
	}
	return append(head, lines...)
}

func (s *remoteActState) optionLines() []string {
	var lines []string
	for _, o := range s.prompt.Options {
		lines = append(lines, "  "+strconv.Itoa(o.Number)+". "+o.Label)
	}
	return lines
}

func (m *Model) remoteLines(width int) []string {
	s := &m.remote
	width = max(1, width)
	s.width = width
	where := common.CleanLine(s.machine, 20)
	name := common.CleanLine(s.name, max(8, min(40, width-30)))
	switch s.mode {
	case remoteClose:
		return []string{
			"Close " + name + " on " + where + "?",
			"It wraps up and starts again as a new conversation there, with " + where + "'s own checks.",
			"Its Arbor must be running there.",
			"y closes, any other key keeps it",
		}
	case remoteStart:
		return m.remoteStartLines(width)
	case remoteAnswer, remoteReply, remoteNone:
	}
	in := s.area()
	li := in.LineInfo()
	lines := []string{"Reply to " + name + " on " + where + " (Enter sends, Esc cancels):", "Ctrl+J or Alt+Enter: new line"}
	if s.maybe {
		lines = append(lines, strings.Split(ansi.Wordwrap("This may have arrived already: look at "+name+" before Enter sends it again.", width, ""), "\n")...)
	}
	rows, top, total := ui.RenderReplyBox(ui.ReplyBox{Text: in.Value(), Row: in.Line(), Col: li.StartColumn + li.ColumnOffset, Top: s.top}, width)
	s.top = top
	if top > 0 {
		lines = append(lines, "  ↑ "+strconv.Itoa(top)+" more above")
	}
	lines = append(lines, rows...)
	if below := total - top - len(rows); below > 0 {
		lines = append(lines, "  ↓ "+strconv.Itoa(below)+" more below")
	}
	return append(lines, agentsview.ReplyTooLongLines(s.program, s.name, "", in.Value(), width)...)
}

const (
	remoteClosePrefix = "act-close-"
	remoteCloseAsked  = ".json"
	remoteCloseTaken  = ".taken"
	remoteCloseSaid   = ".answer"
	RemoteCloseFresh  = 6 * time.Second
	RemoteCloseWait   = 8 * time.Second
)

type remoteCloseRequest struct {
	At    time.Time `json:"at"`
	Pane  string    `json:"pane"`
	ID    string    `json:"id"`
	Token string    `json:"token"`
}

type remoteCloseAnswer struct {
	Token string `json:"token"`
	Done  bool   `json:"done"`
	Said  string `json:"said"`
}

type remoteCloseMsg struct {
	home string
	req  remoteCloseRequest
}

func remoteClosePath(home, pane, suffix string) string {
	if !machines.ValidPane(pane) {
		return ""
	}
	return filepath.Join(home, remoteClosePrefix+pane[1:]+suffix)
}

func writeWhole(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".act-close-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func RequestRemoteClose(home, pane, id, token string, now time.Time) error {
	path := remoteClosePath(home, pane, remoteCloseAsked)
	if path == "" {
		return errors.New("not a tmux pane id: " + pane)
	}
	os.Remove(remoteClosePath(home, pane, remoteCloseSaid))
	return writeWhole(path, remoteCloseRequest{At: now, Pane: pane, ID: id, Token: token})
}

func RemoteCloseAnswer(home, pane, token string) (said string, done, answered bool) {
	data, err := os.ReadFile(remoteClosePath(home, pane, remoteCloseSaid))
	if err != nil {
		return "", false, false
	}
	var a remoteCloseAnswer
	if json.Unmarshal(data, &a) != nil || a.Token != token || a.Said == "" {
		return "", false, false
	}
	return a.Said, a.Done, true
}

func DropRemoteClose(home, pane, token string) {
	for _, suffix := range []string{remoteCloseAsked, remoteCloseSaid} {
		path := remoteClosePath(home, pane, suffix)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var r remoteCloseRequest
		if json.Unmarshal(data, &r) == nil && r.Token == token {
			os.Remove(path)
		}
	}
}

func remoteCloseWaiting(home string) bool {
	found, _ := filepath.Glob(filepath.Join(home, remoteClosePrefix+"*"+remoteCloseAsked))
	return len(found) > 0
}

func (m *Model) remoteCloseLook(now time.Time) tea.Cmd {
	home := m.ws.Home()
	found, _ := filepath.Glob(filepath.Join(home, remoteClosePrefix+"*"+remoteCloseAsked))
	for _, path := range found {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var r remoteCloseRequest
		if json.Unmarshal(data, &r) != nil || remoteClosePath(home, r.Pane, remoteCloseAsked) != path || now.Sub(r.At) > RemoteCloseFresh || r.At.Sub(now) > RemoteCloseFresh {
			os.Remove(path)
			continue
		}
		if !m.remoteCloseHolds(r) {
			continue
		}
		taken := remoteClosePath(home, r.Pane, remoteCloseTaken+"-"+strconv.Itoa(os.Getpid()))
		if os.Rename(path, taken) != nil {
			continue
		}
		os.Remove(taken)
		return func() tea.Msg { return remoteCloseMsg{home: home, req: r} }
	}
	return nil
}

func (m *Model) remoteCloseHolds(r remoteCloseRequest) bool {
	for _, x := range m.agents.RestartRows() {
		if x.Key == r.ID && x.Pane == r.Pane {
			return true
		}
	}
	return false
}

func (m *Model) remoteHeldWhy() string {
	h := m.remoteStopper()
	switch h.kind() {
	case kindText:
		return "someone at that computer is in the middle of typing something in Arbor (" + h.String() + "); try again in a moment"
	case kindAsk:
		return "Arbor there has a question open that waits for an answer (" + h.String() + "); try again once it is answered"
	case kindList, kindPage, kindShown, kindWait:
		return "Arbor there has " + h.String() + " open; try again once it is closed"
	case kindNone:
	}
	return ""
}

func (m *Model) remoteCloseRun(msg remoteCloseMsg) tea.Cmd {
	r := msg.req
	answer := func(done bool, said string) {
		_ = writeWhole(remoteClosePath(msg.home, r.Pane, remoteCloseSaid), remoteCloseAnswer{Token: r.Token, Done: done, Said: common.CleanLine(said, 300)})
	}
	name := ""
	for _, x := range m.agents.RestartRows() {
		if x.Key == r.ID && x.Pane == r.Pane {
			name = common.CleanLine(x.Name, 40)
		}
	}
	held := m.remoteHeldWhy()
	switch {
	case time.Since(r.At) >= RemoteCloseWait:
		return nil
	case m.closeUnderWay():
		answer(false, "a close is already under way there; try again once it is done")
		return nil
	case held != "":
		answer(false, held)
		return nil
	case name == "" && !m.remoteCloseHolds(r):
		answer(false, "that agent is not on the list there any more")
		return nil
	}
	refuse := func(why string, cmds ...tea.Cmd) tea.Cmd {
		answer(false, why)
		return tea.Batch(cmds...)
	}
	rows := m.agents.InboxRows()
	at := slices.IndexFunc(rows, func(x agentsview.Row) bool { return x.Key == r.ID && oneIsAgent(x) })
	switch {
	case at < 0:
		return refuse(name + "'s row can't be shown on the list there")
	case m.hold.elsewhere && !m.rowElsewhere(rows[at]):
		return refuse("the project is held by another Arbor window there; try again once it is free")
	case m.agents.ClaudeListUnknown() && claudeRow(rows[at]):
		return refuse("Claude Code wasn't found on PATH there, so its Arbor can't act on Claude agents until it is back")
	}
	said := m.notice
	cmd := m.closeRowAsk(rows[at])
	if m.closing.phase != closeConfirm || m.closing.key != r.ID {
		why := m.notice
		if why == "" || why == said {
			why = name + " was not closed"
		}
		return refuse(why, cmd)
	}
	if m.closing.forget {
		why := closeMaybeError{m.closing.ritual}.Error()
		release := m.closeClear(&m.closing)
		m.notice = said
		return refuse("Not closed: "+name+": "+why+"; someone at that computer has to look at it and answer :close there", cmd, release)
	}
	if why := m.closeChangedWhy(&m.closing); why != "" {
		release := m.closeClear(&m.closing)
		return refuse("Not closed: "+name+" changed since the check ("+why+")", cmd, release)
	}
	m.closing.far = true
	typed := m.closeType(&m.closing)
	m.notice = "Another computer asked to close " + name + ": it wraps up, then starts again as a new conversation"
	answer(true, "closing "+name+": it wraps up, then starts again as a new conversation")
	return tea.Batch(cmd, typed)
}
