package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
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
	input   textarea.Model
	made    bool
	top     int
	width   int
	prompt  machines.ActResult
	picker  remotePicker
	busyAct string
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
	if key == "c" || !ok || !remoteAgentRow(row) {
		return nil, false
	}
	return m.remoteActStart(row, key), true
}

func (m *Model) remoteInboxKey(rowKey, key string) tea.Cmd {
	for _, row := range m.agents.InboxRows() {
		if row.Key == rowKey && remoteAgentRow(row) {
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
	mach, why := m.remoteMachine(row.Remote.Machine)
	if why != "" {
		m.notice = why
		return nil
	}
	m.remote.machine, m.remote.id, m.remote.pane, m.remote.name, m.remote.key = row.Remote.Machine, row.Remote.ID, row.Remote.Pane, m.remoteName(row), row.Key
	if key == "r" {
		m.remote.shut()
		m.remote.mode = remoteReply
		m.remote.area().Focus()
		return nil
	}
	m.notice = "Asking " + common.CleanLine(mach.Name, 30) + " for " + m.remote.name + "'s question…"
	return m.remoteSend(mach, machines.ActRequest{Act: machines.ActPrompt})
}

func (m *Model) remoteCloseAsk(row agentsview.Row) {
	if !remoteAgentRow(row) {
		m.notice = "Put the cursor on one of " + common.CleanLine(row.Remote.Machine, 30) + "'s agents to close it there"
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
		typed := strings.TrimSpace(in.Value()) != ""
		s.shut()
		if typed {
			m.notice = "Nothing sent"
		}
		return nil
	case msg.Type == tea.KeyEnter && !msg.Paste && !msg.Alt:
		text := strings.TrimSpace(in.Value())
		if text == "" {
			s.shut()
			m.notice = "Nothing sent: the box was empty"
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
		s.shut()
		m.notice = "Sending to " + s.name + " on " + common.CleanLine(mach.Name, 30) + "…"
		return m.remoteSend(mach, machines.ActRequest{Act: machines.ActReply, Text: text})
	case msg.Type == tea.KeyRunes:
		msg.Runes = remoteClean(msg.Runes)
		if len(msg.Runes) == 0 {
			return nil
		}
	}
	in.SetWidth(ui.ReplyAreaWidth(max(1, s.width)))
	var cmd tea.Cmd
	*in, cmd = in.Update(msg)
	if v := in.Value(); utf8.RuneCountInString(v) > tmuxdesk.MaxMessageRunes {
		in.SetValue(string([]rune(v)[:tmuxdesk.MaxMessageRunes]))
		m.notice = "The reply box holds " + strconv.Itoa(tmuxdesk.MaxMessageRunes) + " characters; the rest was not taken"
	}
	return cmd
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
	mach, why := m.remoteMachine(s.machine)
	if why != "" {
		s.shut()
		m.notice = "Nothing chosen: " + why
		return nil
	}
	block := s.prompt.Block
	s.shut()
	m.notice = "Answering " + s.name + " on " + common.CleanLine(mach.Name, 30) + "…"
	return m.remoteSend(mach, machines.ActRequest{Act: machines.ActAnswer, Choice: n, Block: block})
}

func (m *Model) remoteActDone(msg remoteActDoneMsg) tea.Cmd {
	s := &m.remote
	s.busy = false
	where := common.CleanLine(msg.machine, 30)
	if msg.err != nil {
		lead := map[string]string{
			machines.ActReply:   "Not sent to " + msg.name + " on " + where,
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
		s.mode, s.prompt = remoteAnswer, msg.res
		m.notice = ""
		return nil
	}
	m.notice = "On " + where + ": " + common.CleanLine(msg.res.Said, 200)
	return nil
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
	case remoteAnswer:
		lines := []string{name + " on " + where + " asks (a digit answers, Esc cancels):"}
		lines = append(lines, s.prompt.Above...)
		for _, o := range s.prompt.Options {
			lines = append(lines, "  "+strconv.Itoa(o.Number)+". "+o.Label)
		}
		return lines
	case remoteReply, remoteNone:
	}
	in := s.area()
	li := in.LineInfo()
	lines := []string{"Reply to " + name + " on " + where + " (Enter sends, Esc cancels):", "Ctrl+J or Alt+Enter: new line"}
	rows, top, total := ui.RenderReplyBox(ui.ReplyBox{Text: in.Value(), Row: in.Line(), Col: li.StartColumn + li.ColumnOffset, Top: s.top}, width)
	s.top = top
	if top > 0 {
		lines = append(lines, "  ↑ "+strconv.Itoa(top)+" more above")
	}
	lines = append(lines, rows...)
	if below := total - top - len(rows); below > 0 {
		lines = append(lines, "  ↓ "+strconv.Itoa(below)+" more below")
	}
	return lines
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
	switch {
	case time.Since(r.At) >= RemoteCloseWait:
		return nil
	case name == "" && !m.remoteCloseHolds(r):
		answer(false, "that agent is not on the list there any more")
		return nil
	case m.closing.phase != closeNone || m.closeAll != nil:
		answer(false, "a close is already under way there; try again once it is done")
		return nil
	case m.waitBusy() || m.remote.open():
		answer(false, "someone at that computer is in the middle of typing something in Arbor; try again in a moment")
		return nil
	case m.hold.elsewhere && !heldWords["close"] && !m.closeElsewhere("close"):
		answer(false, "the project is held by another Arbor window there; try again once it is free")
		return nil
	}
	prev := ""
	if row, ok := m.agents.CursorRow(); ok {
		prev = row.Key
	}
	refuse := func(why string, cmds ...tea.Cmd) tea.Cmd {
		if prev != "" && m.closing.phase == closeNone {
			m.agents.PointAgentsAt(prev)
		}
		answer(false, why)
		return tea.Batch(cmds...)
	}
	if !m.agents.PointAtAgent(r.ID) || !m.cursorOn(r.ID) {
		return refuse(name + "'s row can't be shown on the list there")
	}
	said := m.notice
	if m.refuseOnUnknownClaude(":close", "") {
		m.notice = said
		return refuse("Claude Code wasn't found on PATH there, so its Arbor can't act on Claude agents until it is back")
	}
	cmd := m.closeCommand("")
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
	typed := m.closeType(&m.closing)
	m.notice = "Another computer asked to close " + name + ": it wraps up, then starts again as a new conversation"
	answer(true, "closing "+name+": it wraps up, then starts again as a new conversation")
	return tea.Batch(cmd, typed)
}
