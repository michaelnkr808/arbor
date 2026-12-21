package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestEscStopsAReplyThatWaitsForTheTypingLock(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	replyReady(t)
	s.m.View()
	lock, err := s.ws.TypingLock(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	held := true
	defer func() {
		if held {
			lock.Release()
		}
	}()
	_, cmd := upd(s.m, keyMsg("r"))
	feed(s.m, cmd)
	if !s.m.agents.ReplyOpen() {
		t.Fatalf("r opened no box (notice %q)", s.m.notice)
	}
	s.m.View()
	upd(s.m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("zzB")})
	s.m.View()
	before := len(s.tmuxCalls(t))
	_, send := upd(s.m, keyMsg("enter"))
	var waits []tea.Cmd
	for _, msg := range messages(send) {
		_, c := s.m.Update(msg)
		waits = append(waits, c)
	}
	if note := s.m.agents.StatusNote(); !strings.Contains(note, "Esc stops") {
		t.Errorf("nothing says the reply waits: note %q, notice %q", note, s.m.notice)
	}
	got := make(chan []tea.Msg, 1)
	go func() { got <- messages(tea.Batch(waits...)) }()
	_, esc := upd(s.m, keyMsg("esc"))
	if !strings.Contains(s.m.notice, "Stopped before it was sent") {
		t.Errorf("Esc did not say the reply was stopped: notice %q", s.m.notice)
	}
	feed(s.m, esc)
	lock.Release()
	held = false
	var msgs []tea.Msg
	select {
	case msgs = <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("the stopped reply still waits")
	}
	for _, msg := range msgs {
		s.m.Update(msg)
	}
	if s.m.agents.ReplyOpen() {
		t.Fatalf("the reply box came back after Esc (notice %q)", s.m.notice)
	}
	for _, k := range []string{"enter", "j", "k", "x"} {
		upd(s.m, keyMsg(k))
	}
	if s.m.agents.ReplyOpen() || replyText(s.m) != "" {
		t.Errorf("a key went into a reply box: %q", replyText(s.m))
	}
	for _, c := range s.tmuxCalls(t)[before:] {
		line := strings.Join(c, " ")
		if c[0] == "load-buffer" || c[0] == "paste-buffer" || c[0] == "set-buffer" || c[0] == "send-keys" || strings.Contains(line, "zz") {
			t.Errorf("tmux was asked to type after Esc: %q", line)
		}
	}
}

func TestAPasteNeverAnswersAQuestion(t *testing.T) {
	reads := map[string][][]tea.KeyMsg{
		"bracketed yes":  {{{Type: tea.KeyRunes, Runes: []rune("yes please"), Paste: true}}},
		"bracketed y":    {{{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true}}},
		"bracketed text": {{{Type: tea.KeyRunes, Runes: []rune("a paragraph\nof text"), Paste: true}}},
		"plain yy":       {{burst("yy")}},
		"plain jj":       {{burst("jj")}},
		"plain y Enter":  {{burst("y"), {Type: tea.KeyEnter}}},
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			s := newFoldScene(t, false, false, true)
			s.m.letterHold = true
			s.m.View()
			s.key("d")
			s.m.View()
			if !s.m.tv.StopPending() {
				t.Fatalf("d did not ask; notice %q", s.m.notice)
			}
			runReads(s.m, read)
			if !s.m.tv.StopPending() || s.child.EndedByYou || !strings.Contains(s.m.notice, "press y or n yourself") {
				t.Errorf("the paste answered: question open %v, ended %v, notice %q", s.m.tv.StopPending(), s.child.EndedByYou, s.m.notice)
			}
		})
	}
}

func TestAPasteNeverAnswersTheCloseQuestion(t *testing.T) {
	for name, read := range map[string][]tea.KeyMsg{
		"bracketed": {{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true}},
		"plain":     {burst("yy")},
	} {
		r := newCloseEnv(t)
		selectAgent(t, r.m, "spec")
		colon(r.m, "close")
		if r.m.closing.phase != closeConfirm {
			t.Fatalf("no question: %q", r.m.notice)
		}
		r.m.letterHold = true
		runReads(r.m, [][]tea.KeyMsg{read})
		if r.m.closing.phase != closeConfirm || !strings.Contains(r.m.notice, "press y or n yourself") {
			t.Errorf("%s: the paste answered :close: phase %v, notice %q", name, r.m.closing.phase, r.m.notice)
		}
	}
}

func altKey(r rune) tea.KeyMsg {
	if r == ' ' {
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}, Alt: true}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}, Alt: true}
}

func sendAll(m *Model, keys ...tea.KeyMsg) {
	var cmds []tea.Cmd
	for _, k := range keys {
		_, c := m.Update(k)
		cmds = append(cmds, c)
	}
	for _, c := range cmds {
		feed(m, c)
	}
}

func TestAnEscInsideAPasteDropsTheRest(t *testing.T) {
	line := func(t *testing.T) *Model {
		m := oneScene(t, 120, 30).m
		m.letterHold = true
		m.View()
		return m
	}
	t.Run("plain paste that opens the line", func(t *testing.T) {
		m := line(t)
		runReads(m, [][]tea.KeyMsg{{burst(":ab"), altKey('c'), burst("d")}})
		if !m.line.open() || m.line.text != "ab" || !strings.Contains(m.notice, "Esc inside the paste") {
			t.Errorf("line %v %q, notice %q; want the line open with ab", m.line.open(), m.line.text, m.notice)
		}
	})
	t.Run("plain paste into the open line", func(t *testing.T) {
		m := line(t)
		upd(m, keyMsg(":"))
		sendAll(m, burst("ab"), altKey('c'), burst("d"))
		if !m.line.open() || m.line.text != "ab" || !strings.Contains(m.notice, "Esc inside the paste") {
			t.Errorf("line %v %q, notice %q; want the line open with ab", m.line.open(), m.line.text, m.notice)
		}
	})
	t.Run("bracketed paste into the open line", func(t *testing.T) {
		m := line(t)
		upd(m, keyMsg(":"))
		sendAll(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("ab\x1bcd"), Paste: true})
		if !m.line.open() || m.line.text != "ab" || !strings.Contains(m.notice, "Esc inside the paste") {
			t.Errorf("line %v %q, notice %q; want the line open with ab", m.line.open(), m.line.text, m.notice)
		}
	})
	for name, keys := range map[string][]tea.KeyMsg{
		"bracketed": {{Type: tea.KeyRunes, Runes: []rune("hello\x1b there"), Paste: true}},
		"plain":     {burst("hello"), altKey(' '), burst("there")},
	} {
		t.Run(name+" paste into the reply box", func(t *testing.T) {
			s := newFoldScene(t, false, false, true)
			replyReady(t)
			s.m.View()
			_, cmd := upd(s.m, keyMsg("r"))
			feed(s.m, cmd)
			s.m.View()
			if !s.m.agents.ReplyOpen() {
				t.Fatalf("r opened no box (notice %q)", s.m.notice)
			}
			s.m.letterHold = true
			sendAll(s.m, keys...)
			if got := replyText(s.m); !s.m.agents.ReplyOpen() || !strings.Contains(got, "> hello") || strings.Contains(got, "there") || !strings.Contains(s.m.notice, "Esc inside the paste") {
				t.Errorf("box %v %q, notice %q; want hello and nothing after the Esc", s.m.agents.ReplyOpen(), got, s.m.notice)
			}
		})
	}
}

func TestADroppedPasteIsNeverSilent(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.letterHold = true
	m.View()
	runReads(m, [][]tea.KeyMsg{{{Type: tea.KeyRunes, Runes: []rune("some pasted words"), Paste: true}}})
	if !strings.Contains(m.notice, "pasted text was not taken") {
		t.Errorf("a paste with no text box to take it was dropped silently: notice %q", m.notice)
	}
}

func TestAPasteWithEditingKeysInTwoReadsNeverRunsTheLine(t *testing.T) {
	bs := tea.KeyMsg{Type: tea.KeyBackspace}
	s := newCloseEnv(t)
	s.m.letterHold = true
	s.m.View()
	runReads(s.m, [][]tea.KeyMsg{{burst(":ab"), bs, bs, bs}, {keyMsg("c"), {Type: tea.KeyEnter}}})
	if s.m.closeAsking() || !s.m.line.open() || s.m.line.text != "c" {
		t.Fatalf("the second read of the paste ran the line: question %v, line %v %q, notice %q", s.m.closeAsking(), s.m.line.open(), s.m.line.text, s.m.notice)
	}
	s.m.pasteEsc.last = time.Time{}
	runReads(s.m, [][]tea.KeyMsg{{{Type: tea.KeyEnter}}})
	if !s.m.closeAsking() {
		t.Errorf("a lone Enter after the paste did not run the line: line %v %q, notice %q", s.m.line.open(), s.m.line.text, s.m.notice)
	}
}

func TestAltEnterRightBehindTypedTextIsALineBreakInTheReplyBox(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	replyReady(t)
	s.m.View()
	_, cmd := upd(s.m, keyMsg("r"))
	feed(s.m, cmd)
	s.m.View()
	if !s.m.agents.ReplyOpen() {
		t.Fatalf("r opened no box (notice %q)", s.m.notice)
	}
	s.m.letterHold = true
	sendAll(s.m, burst("one"), tea.KeyMsg{Type: tea.KeyCtrlJ}, burst("two"), tea.KeyMsg{Type: tea.KeyEnter, Alt: true}, burst("three"))
	if got := replyText(s.m); !strings.Contains(got, "> one") || !strings.Contains(got, "  two") || !strings.Contains(got, "  three") {
		t.Errorf("box %q, notice %q; want the three lines", got, s.m.notice)
	}
}
