package agentsview

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// The reply box of several lines: its keys, its paste, its growth and
// scroll, its count and limit, and what it sends.

// boxScreen is Claude's input box showing lines as typed.
func boxScreen(lines ...string) string {
	return "\n────────────────────────────────\n❯ " + strings.Join(lines, "\n  ") + "\n────────────────────────────────\n  ? for shortcuts\n"
}

// openBox opens the reply box on the rig's agent.
func (r *answerRig) openBox(t *testing.T) {
	t.Helper()
	cmd, used := r.key("r")
	if !used {
		t.Fatal("r not used")
	}
	r.run(t, cmd)
	if !r.s.ReplyOpen() {
		t.Fatalf("the box did not open; notice %q", r.h.notice)
	}
}

func (r *answerRig) value() string { return r.s.agents.Answer.Reply.Input.Value() }

// boxRows are the box's text rows among its drawn lines: not the two hint
// lines, the markers of lines out of sight, or the count.
func boxRows(lines []string) []string {
	var out []string
	for _, l := range lines[2:] {
		if strings.HasPrefix(l, "  ↑ ") || strings.HasPrefix(l, "  ↓ ") || strings.HasSuffix(l, " characters") {
			continue
		}
		out = append(out, l)
	}
	return out
}

// Ctrl+J and Alt+Enter start a new line, Enter sends: the lines go as one
// paste with their breaks (the fake tmux writes a break in an argument as
// 0x1e), and Enter follows once the box shows them.
func TestReplyBoxNewLineKeysAndEnterSends(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, boxScreen("one", "two", "three"))
	r.openBox(t)
	if head := r.s.ReplyLines(); !strings.Contains(head[0], "(Enter sends, Esc cancels):") || head[1] != "Ctrl+J or Alt+Enter: new line" {
		t.Errorf("the hint does not name the keys: %q", head[:2])
	}
	r.typeText("one")
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlJ})
	r.typeText("two")
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	r.typeText("three")
	if got := r.value(); got != "one\ntwo\nthree" {
		t.Fatalf("the box holds %q", got)
	}
	if lines := r.s.ReplyBoxLines(60); len(lines) != 5 || !strings.Contains(lines[2], "one") || !strings.Contains(lines[4], "three") {
		t.Errorf("the box is not 3 rows under its hint: %q", lines)
	}
	cmd, _ := r.key("enter")
	if r.s.ReplyOpen() {
		t.Error("the box stayed open after Enter")
	}
	r.run(t, cmd)
	got := r.typed()
	if len(got) != 2 || !strings.Contains(got[0], " -- one\x1etwo\x1ethree ; if-shell ") || !strings.Contains(got[0], "paste-buffer -p -d -b ") || got[1] != "send-keys -t %7 Enter" {
		t.Errorf("typed %q", got)
	}
	if !strings.HasPrefix(r.h.notice, "Replied to ag") {
		t.Errorf("notice %q", r.h.notice)
	}
}

// Text pasted into the box keeps its line breaks: a CRLF and a lone CR are
// each one break, not two.
func TestReplyBoxPasteKeepsItsLines(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.openBox(t)
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("first\r\nsecond\rthird\nfourth"), Paste: true})
	if got := r.value(); got != "first\nsecond\nthird\nfourth" {
		t.Errorf("the box holds %q", got)
	}
	if r.typed() != nil {
		t.Errorf("a pasted line break sent something: %q", r.typed())
	}
}

// The box grows with its text to ui.ReplyBoxRows rows and then scrolls,
// keeping the cursor's row in sight.
func TestReplyBoxGrowsThenScrolls(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.openBox(t)
	rows := func() []string { return boxRows(r.s.ReplyBoxLines(60)) }
	if got := rows(); len(got) != 1 {
		t.Errorf("an empty box is %d rows", len(got))
	}
	var lines []string
	for i := 1; i <= 20; i++ {
		lines = append(lines, "row"+string(rune('A'+i-1)))
	}
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.Join(lines[:3], "\n")), Paste: true})
	if got := rows(); len(got) != 3 {
		t.Errorf("3 lines drew %d rows: %q", len(got), got)
	}
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("\n" + strings.Join(lines[3:], "\n")), Paste: true})
	got := rows()
	if len(got) != ui.ReplyBoxRows || !strings.Contains(got[len(got)-1], "rowT") || strings.Contains(strings.Join(got, "\n"), "rowA") {
		t.Errorf("20 lines, cursor at the end: %q", got)
	}
	if lines := r.s.ReplyBoxLines(60); lines[2] != "  ↑ 12 more lines above" || strings.Contains(lines[len(lines)-1], "below") {
		t.Errorf("no marker for the lines above: %q", lines)
	}
	for range 15 {
		r.s.HandleKey(tea.KeyMsg{Type: tea.KeyUp})
	}
	got = rows()
	if len(got) != ui.ReplyBoxRows || !strings.Contains(got[0], "rowE") {
		t.Errorf("after 15 Up the cursor's row (rowE) is not the top one: %q", got)
	}
	if lines := r.s.ReplyBoxLines(60); lines[2] != "  ↑ 4 more lines above" || lines[len(lines)-1] != "  ↓ 8 more lines below" {
		t.Errorf("the markers above and below: %q", lines)
	}
	// A long line wraps at the box's width.
	r.s.closeReply()
	r.openBox(t)
	r.typeText(strings.Repeat("word ", 30))
	if got := boxRows(r.s.ReplyBoxLines(40)); len(got) < 4 {
		t.Errorf("150 characters at 40 columns drew %d rows: %q", len(got), got)
	}
}

// The count shows from 80% of the limit; past the limit the text stays whole
// and the box says so. For a reply to a lead the prefix counts.
func TestReplyBoxCountAndLimit(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.openBox(t)
	last := func() string { l := r.s.ReplyBoxLines(60); return l[len(l)-1] }
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.Repeat("a", 7999)), Paste: true})
	if strings.Contains(last(), "characters") {
		t.Errorf("a count far from the limit: %q", last())
	}
	r.typeText("b")
	if got := last(); got != "8,000 of 10,000 characters" {
		t.Errorf("the count: %q", got)
	}
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.Repeat("c", 2050)), Paste: true})
	if n := len([]rune(r.value())); n != 10050 || !strings.Contains(strings.Join(r.s.ReplyBoxLines(200), "\n"), "10,050 characters, Claude Code takes 10,000") {
		t.Errorf("past the limit: %d characters, box %q", n, last())
	}
	r.s.closeReply()
	r.run(t, r.s.BeginReplyToLead("s1", "build the parser"))
	if box := r.s.agents.Answer.Reply; box.Limit != tmuxdesk.MaxMessageRunes-len("Re build the parser: ") {
		t.Errorf("a reply to a lead may have %d characters", box.Limit)
	}
}

// A message cut by tmuxdesk says so with the limit it was cut to.
func TestReplyCutNoticeNamesTheLimit(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.s.Update(ReplyDoneMsg{Name: "ag", Cut: true, Limit: tmuxdesk.MaxMessageRunes, Box: true})
	if r.h.notice != "Replied to ag (cut to 10,000 characters)" {
		t.Errorf("notice %q", r.h.notice)
	}
	r.s.Update(ReplyDoneMsg{Name: "ag", Cut: true})
	if r.h.notice != "Replied to ag (cut to 2,000 characters)" {
		t.Errorf("notice %q", r.h.notice)
	}
}

// A Codex agent: the box says the message goes as one line, and it does.
func TestReplyBoxToCodexSendsOneLine(t *testing.T) {
	r := newAnswerRig(t, "  gpt\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n")
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tcodex\t100\tcodex")
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
	a.CodexPanes = []CodexPane{{Name: "ag", State: CodexIdle, PaneID: "%7", Path: "/w"}}
	r.selectFirst(t)
	idle := "  gpt\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n"
	r.setScreens(t, "_7", idle, idle, "  gpt\n\n› one two\n\n  ? for shortcuts\n")
	r.openBox(t)
	if head := r.s.ReplyLines()[1]; !strings.Contains(head, "Codex gets one line") {
		t.Errorf("the hint does not say it goes as one line: %q", head)
	}
	if box := r.s.agents.Answer.Reply; box.Limit != tmuxdesk.MaxReplyRunes {
		t.Errorf("a Codex box may have %d characters", box.Limit)
	}
	r.typeText("one")
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlJ})
	r.typeText("two")
	cmd, _ := r.key("enter")
	r.run(t, cmd)
	got := r.typed()
	if len(got) != 2 || !strings.Contains(got[0], " -- one two ; if-shell ") || !strings.Contains(got[0], "paste-buffer -p -d -b ") || got[1] != "send-keys -t %7 Enter" {
		t.Errorf("typed %q", got)
	}
}

// A box that already holds a paste: the notice says nothing was typed and
// what to do.
func TestReplyNoticeForABoxThatHoldsAPaste(t *testing.T) {
	got := answerFailure("reply", tmuxdesk.ErrBoxHoldsPaste)
	if !strings.Contains(got, "Nothing was typed") || !strings.Contains(got, "open the agent and send or clear it") {
		t.Errorf("notice %q", got)
	}
}

// A paste into the box is cleaned as the send cleans: a CRLF and a lone CR
// are one break each, an escape sequence (a colour, a terminal title) goes
// whole, and BEL, backspace and a lone ESC are dropped; the rest stays.
func TestReplyBoxCleansAPaste(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.openBox(t)
	for _, c := range []struct{ in, want string }{
		{"one\r\ntwo\rthree", "one\ntwo\nthree"},
		{"start\x07bell\x08bs ok", "startbellbs ok"},
		{"start\x1b[31mRED\x1b[0m end", "startRED end"},
		{"lone\x1b esc", "lone esc"},
		{"a\x1b]0;title\x07b\x1b]2;t\x1b\\c", "abc"},
		{"tab\there", "tab    here"},
	} {
		r.s.agents.Answer.Reply.Input.SetValue("")
		r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(c.in), Paste: true})
		if got := r.value(); got != c.want {
			t.Errorf("%q: the box holds %q, want %q", c.in, got, c.want)
		}
	}
	r.s.agents.Answer.Reply.Input.SetValue("")
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("\x1b[0m\x07"), Paste: true})
	if got := r.value(); got != "" || !r.s.ReplyOpen() {
		t.Errorf("a paste of only control text: box %q, open %v", got, r.s.ReplyOpen())
	}
}

// Enter on an empty box, or one of blank lines, and Esc with text in the
// box close it and say that nothing was sent; Esc on an empty box just
// closes it.
func TestReplyBoxSaysNothingWasSent(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.openBox(t)
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("\n\n  \n"), Paste: true})
	r.key("enter")
	if r.s.ReplyOpen() || r.h.notice != "Nothing sent: the box was empty" || r.typed() != nil {
		t.Errorf("Enter on blank lines: open %v, notice %q, typed %q", r.s.ReplyOpen(), r.h.notice, r.typed())
	}
	r.openBox(t)
	r.typeText("half a thought")
	r.key("esc")
	if r.s.ReplyOpen() || r.h.notice != "Nothing sent" {
		t.Errorf("Esc with text: open %v, notice %q", r.s.ReplyOpen(), r.h.notice)
	}
	r.openBox(t)
	r.h.notice = ""
	r.key("esc")
	if r.s.ReplyOpen() || r.h.notice != "" {
		t.Errorf("Esc on an empty box: open %v, notice %q", r.s.ReplyOpen(), r.h.notice)
	}
}

// The first hint line keeps "Esc cancels" in a narrow panel (an 80-column
// terminal's): the agent's name is cut first.
func TestReplyBoxHintFitsANarrowPanel(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.openBox(t)
	r.s.agents.Answer.Reply.Who.Shown = "a-rather-long-agent-name-for-a-panel"
	for _, width := range []int{47, 60} { // 47: the panel of an 80-column terminal
		lines := r.s.ReplyBoxLines(width)
		for _, l := range lines[:2] {
			if n := len([]rune(l)); n > width {
				t.Errorf("width %d: %q is %d wide", width, l, n)
			}
		}
		if !strings.HasSuffix(lines[0], "(Enter sends, Esc cancels):") {
			t.Errorf("width %d: %q", width, lines[0])
		}
	}
}

// Another window types into an agent (it holds the typing lock): the reply
// waits, and when the lock stays taken nothing is typed and the bottom line
// says why.
func TestReplyWaitsForAnotherWindowsTyping(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, boxScreen("hello"))
	lock, err := r.s.host.Workspace().TypingLock(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	old := replyLockWait
	replyLockWait = 100 * time.Millisecond
	defer func() { replyLockWait = old }()
	r.openBox(t)
	r.typeText("hello")
	cmd, _ := r.key("enter")
	r.run(t, cmd)
	if r.typed() != nil || r.h.notice != "Another Arbor window is typing into an agent; nothing was typed, try again in a moment. Your message is back in the box" {
		t.Errorf("typed %q, notice %q", r.typed(), r.h.notice)
	}
	if !r.s.ReplyOpen() || r.value() != "hello" {
		t.Fatalf("the message is not back in the box: open %v, %q", r.s.ReplyOpen(), r.value())
	}
	lock.Release()
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, boxScreen("hello"))
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	if got := r.typed(); len(got) != 2 || !strings.HasPrefix(r.h.notice, "Replied to ag") {
		t.Errorf("after the lock: typed %q, notice %q", got, r.h.notice)
	}
}

// Arbor quitting while a reply waits for another window's typing stops the
// wait at once: nothing is typed, and the reply does not sit out the wait.
func TestReplyWaitForTheTypingLockStopsOnCancel(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, boxScreen("hello"))
	lock, err := r.s.host.Workspace().TypingLock(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	old := replyLockWait
	replyLockWait = time.Hour
	defer func() { replyLockWait = old }()
	r.openBox(t)
	r.typeText("hello")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.s.agents.Ctx = ctx
	cmd, _ := r.key("enter")
	done := make(chan struct{})
	go func() {
		r.run(t, cmd)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the reply still waits for the typing lock after its context was cancelled")
	}
	if r.typed() != nil || !strings.HasPrefix(r.h.notice, "Stopped before it was sent") {
		t.Errorf("typed %q, notice %q", r.typed(), r.h.notice)
	}
}

func TestAReplyThatWaitsForTheTypingLockSaysSo(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, boxScreen("hello"))
	lock, err := r.s.host.Workspace().TypingLock(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	old := replyLockWait
	replyLockWait = time.Hour
	defer func() { replyLockWait = old }()
	r.openBox(t)
	r.typeText("hello")
	cmd, _ := r.key("enter")
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the send waited for the lock without saying so")
	}
	next, _ := r.s.Update(msg)
	if note := r.s.StatusNote(); !strings.Contains(note, "another Arbor window") || !strings.Contains(note, "Esc stops") {
		t.Fatalf("status note %q, notice %q", note, r.h.notice)
	}
	if next == nil {
		t.Fatal("the wait did not go on")
	}
	if got := r.s.StopWaitingReply(); !strings.HasPrefix(got, "Stopped before it was sent") {
		t.Fatalf("stop said %q", got)
	}
	if note := r.s.StatusNote(); strings.Contains(note, "Esc stops") {
		t.Errorf("the note stayed after the stop: %q", note)
	}
	go func() { done <- next() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the stopped wait went on")
	}
	if r.typed() != nil {
		t.Errorf("typed %q", r.typed())
	}
}

func TestReplyWaitThatEndsAfterAKeyKeepsTheTextOutOfAnyBox(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, boxScreen("hello"))
	lock, err := r.s.host.Workspace().TypingLock(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	old := replyLockWait
	replyLockWait = 20 * time.Millisecond
	defer func() { replyLockWait = old }()
	r.openBox(t)
	r.typeText("hello")
	cmd, _ := r.key("enter")
	r.s.NoteUserInput()
	r.run(t, cmd)
	if r.s.ReplyOpen() || r.typed() != nil || !strings.HasSuffix(r.h.notice, "Your message is kept: r on ag brings it back") {
		t.Fatalf("open %v, typed %q, notice %q", r.s.ReplyOpen(), r.typed(), r.h.notice)
	}
	if k := r.s.agents.Answer.Kept; k == nil || k.Text != "hello" {
		t.Fatalf("kept %+v", k)
	}
}

// A send that typed nothing (the agent's box held a draft) gives the text
// back: the box opens again with it, the cursor at its end, and the bottom
// line says why. With the cursor on another row by then, the text is kept
// for r on that agent.
func TestReplyBoxGetsItsTextBackWhenNothingWasTyped(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, boxScreen("a draft"))
	r.openBox(t)
	r.typeText("line one")
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlJ})
	r.typeText("line two")
	cmd, _ := r.key("enter")
	r.run(t, cmd)
	if r.typed() != nil || !r.s.ReplyOpen() || r.value() != "line one\nline two" || !strings.HasSuffix(r.h.notice, "already holds text; open the agent and send or clear it. Your message is back in the box") {
		t.Fatalf("typed %q, open %v, box %q, notice %q", r.typed(), r.s.ReplyOpen(), r.value(), r.h.notice)
	}
	r.typeText("!")
	if r.value() != "line one\nline two!" {
		t.Errorf("the cursor is not at the end: %q", r.value())
	}
	// The failure comes back while a box is open again (another reply begun):
	// the text is kept, and r on the agent brings it back.
	r.s.agents.Answer.Sending = &keptReply{Who: r.s.agents.Answer.Reply.Who, Text: "kept text"}
	r.s.agents.Answer.Reply.Input.SetValue("")
	r.s.Update(ReplyDoneMsg{Name: "ag", Err: tmuxdesk.ErrBoxNotEmpty, Box: true})
	if r.value() != "" || !strings.HasSuffix(r.h.notice, "Your message is kept: r on ag brings it back") {
		t.Fatalf("box %q, notice %q", r.value(), r.h.notice)
	}
	r.s.closeReply()
	r.setScreens(t, "_7", idleClaudeScreen)
	r.openBox(t)
	if r.value() != "kept text" || r.h.notice != "Your message is back in the box" {
		t.Errorf("r again: box %q, notice %q", r.value(), r.h.notice)
	}
}
