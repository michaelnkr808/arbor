package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// The reply box's messages of several lines (ReplyMessage): the cleaning that
// keeps line breaks, the look after the paste for each shape Claude Code
// draws, and the paste itself (an argument when it fits, load-buffer's
// standard input when it does not).

// What Claude Code 2.1.337 showed in its box for a paste (captured live,
// 2026-12-06): up to 3 lines as typed, the lines after the first under the
// "❯" line; from 4 lines (or one line of more than about 800 characters) a
// stand-in. The rules are the ones it draws around its box, the top one with
// the session's name.
const (
	realRuleTop  = "─────────────────────────────────────────────── arbtest-real ─"
	realRule     = "──────────────────────────────────────────────────────────────"
	narrowRule   = "────────────────────"
	realThree    = "Line one: reply with just OK.\nLine two: apples\nLine three: pears"
	realThreeBox = "  one hundred eighty-three\n\n" + realRuleTop + "\n❯ Line one: reply with just OK.\n  Line two: apples\n  Line three: pears\n" + realRule + "\n  ⏵⏵ auto mode on (shift+tab to cycle)\n"
)

// standInBox is the box with Claude's stand-in for a long paste in it.
func standInBox(standIn string) string {
	return "⏺ BANANA\n\n" + realRuleTop + "\n❯ " + standIn + "\n" + realRule + "\n  paste again to expand\n"
}

// linesOf is n numbered lines of about width characters each.
func linesOf(n, width int) string {
	var lines []string
	for i := 1; i <= n; i++ {
		head := fmt.Sprintf("line %d: ", i)
		lines = append(lines, head+strings.Repeat("x", max(1, width-len(head))))
	}
	return strings.Join(lines, "\n")
}

func TestCleanMessage(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"CRLF, CR and LF are each one break", "one\r\ntwo\rthree\nfour", "one\ntwo\nthree\nfour"},
		{"a tab is four spaces", "a\tb\n\tindented", "a    b\n    indented"},
		{"an indent and runs of spaces stay", "def f():\n    return  1", "def f():\n    return  1"},
		{"spaces at the end of a line go", "a   \nb \t\nc", "a\nb\nc"},
		{"at most two blank lines in a row", "a\n\n\n\n\nb\n\nc", "a\n\n\nb\n\nc"},
		{"a line of spaces is blank", "a\n   \n \n  \n\nb", "a\n\n\nb"},
		{"blank lines and spaces around go", "\n \n\t\n  hello\n\n\n", "hello"},
		{"hidden characters go", "a\xe2\x80\x8bb\xe2\x80\xaec\x1b[0m d\xc2\xadE\x07f\xef\xb8\x8f", "abc[0m dEf"},
		{"other white space is one space", "a\xc2\xa0b\x0bc", "a b c"},
		{"Unicode line breaks are breaks", "a\xe2\x80\xa8b\xe2\x80\xa9c\xc2\x85d", "a\nb\nc\nd"},
		{"nothing left", "\x1b\x07\n\xe2\x80\x8b \t", ""},
	} {
		got, cut := CleanMessage(c.in)
		if got != c.want || cut {
			t.Errorf("%s: got %q (cut %v), want %q", c.name, got, cut, c.want)
		}
	}
	long, cut := CleanMessage(strings.Repeat("é", MaxMessageRunes+50))
	if !cut || utf8.RuneCountInString(long) != MaxMessageRunes || !utf8.ValidString(long) {
		t.Errorf("long: %d characters, cut %v", utf8.RuneCountInString(long), cut)
	}
	edge, cut := CleanMessage(strings.Repeat("a", MaxMessageRunes-1) + "\n\nb")
	if !cut || edge != strings.Repeat("a", MaxMessageRunes-1) {
		t.Errorf("a cut at a line break: %d characters ending %q, cut %v", len(edge), edge[len(edge)-3:], cut)
	}
	if _, cut := CleanMessage(realThree); cut {
		t.Error("a short message was reported as cut")
	}
}

// The look after the paste, on the real shapes: the whole message as typed,
// the stand-in with the right number of lines (also wrapped in a narrow
// pane), and nothing else.
func TestMessageShownTakesOnlyThisMessage(t *testing.T) {
	long := linesOf(25, 120)
	one := strings.Repeat("y", 900)
	for _, c := range []struct {
		name, screen, text string
		want               bool
	}{
		{"3 lines as typed", realThreeBox, realThree, true},
		{"3 lines wrapped in a narrow pane", "\n" + narrowRule + "\n❯ Line one: reply with\n   just OK.\n  Line two: apples\n  Line three:\n  pears\n" + narrowRule + "\n", realThree, true},
		{"one line as typed", "\n" + realRuleTop + "\n❯ hello there\n" + realRule + "\n", "hello there", true},
		{"25 lines: the stand-in", standInBox("[Pasted text #1 +24 lines]"), long, true},
		{"4 lines: the stand-in", standInBox("[Pasted text #12 +3 lines]"), "a\nb\nc\nd", true},
		{"one long line: the stand-in", standInBox("[Pasted text #11]"), one, true},
		{"the stand-in wrapped", "\n" + narrowRule + "\n❯ [Pasted text #1 +24\n  lines]\n" + narrowRule + "\n", long, true},
		{"the stand-in for another number of lines", standInBox("[Pasted text #1 +23 lines]"), long, false},
		{"the stand-in for lines, the message one line", standInBox("[Pasted text #3 +1 lines]"), one, false},
		{"the stand-in for one line, the message lines", standInBox("[Pasted text #3]"), "a\nb\nc\nd", false},
		{"two stand-ins", standInBox("[Pasted text #1 +24 lines][Pasted text #2 +24 lines]"), long, false},
		{"only the first line", "\n" + realRuleTop + "\n❯ Line one: reply with just OK.\n" + realRule + "\n", realThree, false},
		{"old text before it", "\n" + realRuleTop + "\n❯ draftLine one: reply with just OK.\n  Line two: apples\n  Line three: pears\n" + realRule + "\n", realThree, false},
		{"an empty box", "\n" + realRuleTop + "\n❯\n" + realRule + "\n", realThree, false},
		{"the box is not closed", "\n" + realRuleTop + "\n❯ Line one: reply with just OK.\n  Line two: apples\n  Line three: pears\n", realThree, false},
		{"no rule above the ❯ line", "\n❯ Line one: reply with just OK.\n  Line two: apples\n  Line three: pears\n" + realRule + "\n", realThree, false},
		{"it works", realThreeBox + "  ✻ Working (3s · esc to interrupt)\n", realThree, false},
		{"a menu", realThreeBox + "Enter to select · ↑/↓ to navigate · Esc to cancel\n", realThree, false},
		{"a permission prompt", claudeBashPrompt, realThree, false},
	} {
		if got := messageShown(c.screen, c.text); got != c.want {
			t.Errorf("%s: messageShown = %v, want %v", c.name, got, c.want)
		}
	}
}

// pasteCalls are the calls that type: set-buffer or load-buffer (with the
// paste), send-keys and delete-buffer, with a line break of an argument
// back as "\n".
func pasteCalls(t *testing.T, log string) [][]string {
	t.Helper()
	var out [][]string
	for _, c := range calls(t, log) {
		switch c[0] {
		case "send-keys", "set-buffer", "load-buffer", "paste-buffer", "delete-buffer":
			for i := range c {
				c[i] = strings.ReplaceAll(c[i], "\x1e", "\n")
			}
			out = append(out, c)
		}
	}
	return out
}

func pressedEnter(calls [][]string) bool {
	for _, c := range calls {
		if c[0] == "send-keys" && c[len(c)-1] == "Enter" {
			return true
		}
	}
	return false
}

// Three lines go as one bracketed paste with their line breaks (a CRLF
// becomes one break), and Enter follows once the box shows all three.
func TestReplyMessageSendsLinesThenEnter(t *testing.T) {
	d, log := answerDesk(t, claudeIdle, realThreeBox)
	cut, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, "Line one: reply with just OK.\r\nLine two: apples\nLine three: pears  ")
	if err != nil || cut {
		t.Fatalf("cut %v err %v", cut, err)
	}
	got := pasteCalls(t, log)
	if len(got) != 2 {
		t.Fatalf("typed %q", got)
	}
	name := got[0][2]
	want := append([]string{"set-buffer", "-b", name, "--", realThree, ";"}, pasteGuardOf(name, true)...)
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("paste call %q\nwant %q", got[0], want)
	}
	if !reflect.DeepEqual(got[1], []string{"send-keys", "-t", "%7", "Enter"}) {
		t.Errorf("enter call %q", got[1])
	}
}

// A message longer than one tmux argument may be goes on load-buffer's
// standard input, exact, in the same one call that pastes it; Enter follows
// once the box shows the stand-in for that many lines.
func TestReplyMessageLongGoesThroughLoadBuffer(t *testing.T) {
	text := linesOf(30, 300)
	if len(text) < MaxSendBytes {
		t.Fatalf("the message is only %d bytes", len(text))
	}
	stdin := filepath.Join(t.TempDir(), "stdin")
	t.Setenv("FAKE_TMUX_STDIN", stdin)
	d, log := answerDesk(t, claudeIdle, standInBox("[Pasted text #2 +29 lines]"))
	cut, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, text)
	if err != nil || cut {
		t.Fatalf("cut %v err %v", cut, err)
	}
	got := pasteCalls(t, log)
	if len(got) != 2 {
		t.Fatalf("typed %q", got)
	}
	name := got[0][2]
	want := append([]string{"load-buffer", "-b", name, "-", ";"}, pasteGuardOf(name, true)...)
	if !strings.HasPrefix(name, "arbor-reply-") || !reflect.DeepEqual(got[0], want) {
		t.Errorf("paste call %q\nwant %q", got[0], want)
	}
	if data, err := os.ReadFile(stdin); err != nil || string(data) != text {
		t.Errorf("load-buffer read %d bytes (err %v), want the %d of the message", len(data), err, len(text))
	}
	if !reflect.DeepEqual(got[1], []string{"send-keys", "-t", "%7", "Enter"}) {
		t.Errorf("enter call %q", got[1])
	}
	// The stand-in for one line fewer is another paste: no Enter.
	d, log = answerDesk(t, claudeIdle, standInBox("[Pasted text #2 +28 lines]"))
	if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, text); !errors.Is(err, ErrScreenChanged) || pressedEnter(pasteCalls(t, log)) {
		t.Errorf("another stand-in: err %v, typed %q", err, pasteCalls(t, log))
	}
}

// The screen is not the message in the box after the paste: the text stays in
// the box, Enter is not pressed.
func TestReplyMessageDoesNotPressEnterWhenTheBoxIsNotTheMessage(t *testing.T) {
	for name, after := range map[string]string{
		"a permission prompt came up": claudeBashPrompt,
		"only the first line":         "\n" + realRuleTop + "\n❯ Line one: reply with just OK.\n" + realRule + "\n",
		"the lines joined, one lost":  "\n" + realRuleTop + "\n❯ Line one: reply with just OK. Line two: apples\n" + realRule + "\n",
		"old text before it":          "\n" + realRuleTop + "\n❯ draftLine one: reply with just OK.\n  Line two: apples\n  Line three: pears\n" + realRule + "\n",
		"a stand-in for 4 lines":      standInBox("[Pasted text #1 +3 lines]"),
		"it started working":          realThreeBox + "✻ Working (3s · esc to interrupt)\n",
	} {
		d, log := answerDesk(t, claudeIdle, after)
		_, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, realThree)
		if !errors.Is(err, ErrScreenChanged) {
			t.Errorf("%s: err = %v", name, err)
		}
		if pressedEnter(pasteCalls(t, log)) {
			t.Errorf("%s: Enter was pressed", name)
		}
	}
}

// A narrow pane: the box scrolls and shows only the message's end under
// "↑ N more"; that end is enough, another end is not.
func TestReplyMessageIntoAScrolledBox(t *testing.T) {
	scrolled := func(end string) string {
		return "\n─── ↑ 4 more ─────────────────────────────────────── repo-81 ─\n" + end + "\n" + realRule + "\n  Sonnet 5.5\n"
	}
	d, log := answerDesk(t, claudeIdle, scrolled("  Line two: apples\n  Line three: pears"))
	if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, realThree); err != nil || !pressedEnter(pasteCalls(t, log)) {
		t.Errorf("scrolled: err %v, typed %q", err, pasteCalls(t, log))
	}
	d, log = answerDesk(t, claudeIdle, scrolled("  Line two: bananas\n  Line three: pears"))
	if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, realThree); !errors.Is(err, ErrScreenChanged) || pressedEnter(pasteCalls(t, log)) {
		t.Errorf("another end: err %v, typed %q", err, pasteCalls(t, log))
	}
}

// A Codex agent gets the message as one line, as every reply before.
func TestReplyMessageToCodexIsOneLine(t *testing.T) {
	d, log := answerDesk(t, idleScreen, "  gpt\n\n› one two three\n\n  ? for shortcuts\n")
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tcodex\t100\tcodex")
	if _, err := d.ReplyMessage(context.Background(), Target{PaneID: "%7", Session: "ag"}, ProgramCodex, "one\ntwo\r\nthree"); err != nil {
		t.Fatal(err)
	}
	got := pasteCalls(t, log)
	if len(got) != 2 || got[0][0] != "set-buffer" || got[0][4] != "one two three" || !pressedEnter(got) {
		t.Errorf("typed %q", got)
	}
}

// The first character rule sees the message's first character, after blank
// lines and spaces.
func TestReplyMessageRefusesCommandPrefixes(t *testing.T) {
	for _, text := range []string{"/clear\nmore", "\n\n  !rm -rf x\nok", "\t# remember\nthis"} {
		d, log := answerDesk(t, claudeIdle, typedIdle("x"))
		_, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, text)
		if err == nil || !strings.Contains(err.Error(), "which the agent would treat as a command") {
			t.Errorf("%q: err = %v", text, err)
		}
		if got := pasteCalls(t, log); len(got) != 0 {
			t.Errorf("%q: typed %q", text, got)
		}
	}
}

// Over the limit: refused whole, with its length, and nothing is typed.
func TestReplyMessageRefusesOneTooLong(t *testing.T) {
	d, log := answerDesk(t, claudeIdle, standInBox("[Pasted text #1 +4 lines]"))
	text := strings.Repeat(strings.Repeat("z", 1999)+"\n", 6)
	cut, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, text)
	if cut || err == nil || !strings.Contains(err.Error(), "11,999 characters, Claude Code takes 10,000") {
		t.Errorf("cut %v err %v", cut, err)
	}
	if got := pasteCalls(t, log); len(got) != 0 {
		t.Errorf("typed %d calls", len(got))
	}
}

// A failed load-buffer leaves no buffer behind and presses nothing.
func TestFailedLoadBufferDeletesTheBuffer(t *testing.T) {
	d, log := answerDesk(t, claudeIdle)
	t.Setenv("FAKE_TMUX_FAIL_PASTE", "1")
	if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, linesOf(30, 300)); err == nil {
		t.Fatal("the failure was not reported")
	}
	got := pasteCalls(t, log)
	if len(got) != 2 || got[0][0] != "load-buffer" || got[1][0] != "delete-buffer" || got[1][2] != got[0][2] {
		t.Errorf("typed %q", got)
	}
}

// load-buffer is not a read: a read-only desk (arbor report) refuses it.
func TestLoadBufferIsRefusedOnAReadOnlyDesk(t *testing.T) {
	d, log := fakeDesk(t, false)
	d.ReadOnly = true
	if err := d.tmuxInput(context.Background(), time.Second, "x", "load-buffer", "-b", "b", "-"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("err = %v", err)
	}
	if len(calls(t, log)) != 0 {
		t.Errorf("tmux was called: %q", calls(t, log))
	}
}

// Through a real (private) tmux server: one call carries a message of
// 10,000 four-byte characters (near the most a message may have, 40,000
// bytes) into a pane exact, and one of
// just under MaxSendBytes as an argument. The pane reads raw bytes, so what
// arrives is what tmux pasted: the text, each line break as a carriage return
// (paste-buffer's separator), with no bracket around it (the reader did not
// ask for one).
func TestPasteCarriesTheLongestMessageThroughRealTmux(t *testing.T) {
	d, run := privateDesk(t)
	for name, text := range map[string]string{
		"load-buffer": strings.Repeat(strings.Repeat("\xf0\x9d\x84\x9e", 499)+"\n", 20), // 10,000 characters, 39,940 bytes
		"set-buffer":  linesOf(30, 300)[:MaxSendBytes-1],
	} {
		if name == "load-buffer" && (len(text) < maxMessageBytes-100 || utf8.RuneCountInString(text) != MaxMessageRunes) {
			t.Fatalf("the message is %d bytes, %d characters", len(text), utf8.RuneCountInString(text))
		}
		out := filepath.Join(t.TempDir(), "got")
		want := strings.ReplaceAll(text, "\n", "\r")
		reader := fmt.Sprintf("stty raw -echo; head -c %d > %s", len(want), out)
		pane := strings.TrimSpace(run("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "paste-"+strings.ReplaceAll(name, "-", ""), "sh", "-c", reader+"; sleep 600"))
		if tellsBracketedPaste(run, pane) {
			t.Skip("this tmux tells bracketed paste, so Arbor refuses lines into this reader; TestTheLongestMessageFollowsThePanesBracketedPaste covers it")
		}
		time.Sleep(300 * time.Millisecond) // the reader is raw before the paste
		g := agentGuard{pane: pane, token: replyToken()}
		if _, err := d.captureForPaste(context.Background(), pane, false, g.token); err != nil {
			t.Fatal(err)
		}
		if err := d.paste(context.Background(), g, text); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		deadline := time.Now().Add(10 * time.Second)
		var got []byte
		for time.Now().Before(deadline) {
			if got, _ = os.ReadFile(out); len(got) >= len(want) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if string(got) != want {
			t.Errorf("%s: the pane got %d bytes, want %d", name, len(got), len(want))
		}
		if bufs := run("list-buffers", "-F", "#{buffer_name}"); strings.Contains(bufs, "arbor-reply") {
			t.Errorf("%s: a buffer stayed behind: %q", name, bufs)
		}
	}
}

// captures is how many times the pane was read.
func captures(t *testing.T, log string) int {
	t.Helper()
	n := 0
	for _, c := range calls(t, log) {
		if c[0] == "capture-pane" {
			n++
		}
	}
	return n
}

// A box that already shows a stand-in is refused before anything is typed:
// after the paste the look could not tell the old stand-in from the new one
// (the same number of lines, or both one long line), and Enter would send the
// old paste. Every reply to a Claude agent is refused so, the one-line ones
// too.
func TestReplyRefusesABoxThatAlreadyHoldsAPaste(t *testing.T) {
	long, one := linesOf(25, 120), strings.Repeat("y", 900)
	for _, c := range []struct{ name, before, text string }{
		{"an older stand-in with the same line count", standInBox("[Pasted text #1 +24 lines]"), long},
		{"an older one-long-line stand-in", standInBox("[Pasted text #1]"), one},
		{"an older stand-in after typed text", standInBox("see [Pasted text #3 +2 lines]"), realThree},
	} {
		d, log := answerDesk(t, c.before, standInBox("[Pasted text #1 +24 lines]"))
		if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, c.text); !errors.Is(err, ErrBoxHoldsPaste) {
			t.Errorf("%s: err = %v", c.name, err)
		}
		if got := pasteCalls(t, log); len(got) != 0 {
			t.Errorf("%s: typed %q", c.name, got)
		}
	}
	d, log := answerDesk(t, standInBox("[Pasted text #1]"), standInBox("[Pasted text #1]"))
	if _, err := d.Reply(context.Background(), agTarget, ProgramClaude, one); !errors.Is(err, ErrBoxHoldsPaste) || len(pasteCalls(t, log)) != 0 {
		t.Errorf("a one-line reply: err %v, typed %q", err, pasteCalls(t, log))
	}
}

// After the paste the box must hold exactly one stand-in, of this message's
// shape: two stand-ins (an older one drawn beside the new) send nothing.
func TestReplyMessageRefusesTwoStandIns(t *testing.T) {
	long := linesOf(25, 120)
	d, log := answerDesk(t, claudeIdle, standInBox("[Pasted text #1 +24 lines] [Pasted text #2 +24 lines]"))
	if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, long); !errors.Is(err, ErrScreenChanged) || pressedEnter(pasteCalls(t, log)) {
		t.Errorf("err %v, typed %q", err, pasteCalls(t, log))
	}
}

// A slow redraw: the box still looks empty at the first look and the second,
// and shows the message at the third; Enter goes then. A box that never shows
// it is read lookAgainTimes times after the paste, and nothing is pressed.
func TestReplyMessageWaitsForASlowRedraw(t *testing.T) {
	d, log := answerDesk(t, claudeIdle, claudeIdle, claudeIdle, realThreeBox)
	if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, realThree); err != nil || !pressedEnter(pasteCalls(t, log)) {
		t.Errorf("late: err %v, typed %q", err, pasteCalls(t, log))
	}
	if n := captures(t, log); n != 4 {
		t.Errorf("late: read the pane %d times, want 4 (once before, three after)", n)
	}
	d, log = answerDesk(t, claudeIdle)
	if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, realThree); !errors.Is(err, ErrScreenChanged) || pressedEnter(pasteCalls(t, log)) {
		t.Errorf("never: err %v, typed %q", err, pasteCalls(t, log))
	}
	if n := captures(t, log); n != 1+lookAgainTimes {
		t.Errorf("never: read the pane %d times, want %d", n, 1+lookAgainTimes)
	}
}

// Text already in Claude's box (a draft, another window's reply left
// there) refuses before anything is typed, so nothing is pasted onto it;
// Claude's dim placeholder, with the cursor as an inverse first letter (as
// captured with its styles), is an empty box and the message goes.
func TestReplyRefusesABoxThatHoldsTextBeforePasting(t *testing.T) {
	draft := "\n" + realRuleTop + "\n❯ an unsent draft\n" + realRule + "\n  ⏵⏵ auto mode on (shift+tab to cycle)\n"
	half := "\n" + realRuleTop + "\n❯\xc2\xa0\x1b[2mTry \"fix\x1b[0m half typed\n" + realRule + "\n"
	for name, before := range map[string]string{"a draft": draft, "typed text after a dim start": half} {
		d, log := answerDesk(t, before, realThreeBox)
		if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, realThree); !errors.Is(err, ErrBoxNotEmpty) {
			t.Errorf("%s: err = %v", name, err)
		}
		if got := pasteCalls(t, log); len(got) != 0 {
			t.Errorf("%s: typed %q", name, got)
		}
	}
	placeholder := "\n" + realRuleTop + "\n❯\xc2\xa0\x1b[7mT\x1b[0m\x1b[2mry \"fix lint errors\"\x1b[0m\n" + realRule + "\n  ? for shortcuts\n"
	d, log := answerDesk(t, placeholder, realThreeBox)
	if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, realThree); err != nil || !pressedEnter(pasteCalls(t, log)) {
		t.Errorf("the placeholder: err %v, typed %q", err, pasteCalls(t, log))
	}
	if typed, found := ClaudeInputText(placeholder); typed != "" || !found {
		t.Errorf("the placeholder read as %q (found %v)", typed, found)
	}
}

// The look after the paste takes a scrolled box (a narrow pane) when the box
// was empty before it; pasteReply refuses a box that holds text before
// anything is pasted (TestReplyRefusesABoxThatHoldsTextBeforePasting).
func TestScrolledBoxIsTakenWhenItWasEmpty(t *testing.T) {
	scrolled := "\n─── ↑ 4 more ─────────────────────────────────────── repo-81 ─\n  Line two: apples\n  Line three: pears\n" + realRule + "\n  Sonnet 5.5\n"
	d, log := answerDesk(t, claudeIdle, scrolled)
	if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, realThree); err != nil || !pressedEnter(pasteCalls(t, log)) {
		t.Errorf("empty before: err %v, typed %q", err, pasteCalls(t, log))
	}
}

// A send cancelled while the buffer loads still deletes the buffer: the
// cleanup does not use the cancelled context.
func TestCancelledLoadStillDeletesTheBuffer(t *testing.T) {
	d, log := answerDesk(t, claudeIdle)
	t.Setenv("FAKE_TMUX_SLOW_LOAD", "5")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := d.paste(ctx, agentGuard{pane: "%7", token: replyToken()}, linesOf(30, 300)); err == nil {
		t.Fatal("the cancel was not reported")
	}
	got := pasteCalls(t, log)
	if len(got) != 2 || got[0][0] != "load-buffer" || got[1][0] != "delete-buffer" || got[1][2] != got[0][2] {
		t.Errorf("typed %q", got)
	}
}

// After the paste the agent shows that it works, then the box with the
// message: the looking stops at the working screen, and nothing is pressed
// (a later read must not send what the agent may have taken already).
func TestReplyMessageStopsLookingWhenTheAgentWorks(t *testing.T) {
	d, log := answerDesk(t, claudeIdle, realThreeBox+"✻ Working (1s · esc to interrupt)\n", realThreeBox)
	if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, realThree); !errors.Is(err, ErrScreenChanged) || pressedEnter(pasteCalls(t, log)) {
		t.Errorf("err %v, typed %q", err, pasteCalls(t, log))
	}
	if n := captures(t, log); n != 2 {
		t.Errorf("read the pane %d times, want 2", n)
	}
}

// A reply that was pasted but not sent says so (ErrLeftInBox, which is also
// ErrScreenChanged for the callers that read that); a refusal before the
// paste is not ErrLeftInBox: nothing was typed.
func TestReplyErrorSaysWhetherTheTextIsInTheBox(t *testing.T) {
	d, _ := answerDesk(t, claudeIdle, claudeIdle)
	_, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, realThree)
	if !errors.Is(err, ErrLeftInBox) || !errors.Is(err, ErrScreenChanged) {
		t.Errorf("pasted, not seen: err = %v", err)
	}
	for name, before := range map[string]string{
		"a draft in the box": "\n" + realRuleTop + "\n❯ draft\n" + realRule + "\n",
		"it works":           realThreeBox + "✻ Working (1s · esc to interrupt)\n",
	} {
		d, _ := answerDesk(t, before)
		if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, realThree); err == nil || errors.Is(err, ErrLeftInBox) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
