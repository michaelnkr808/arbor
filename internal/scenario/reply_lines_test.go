package scenario

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The reply box of several lines, end to end: the real Arbor in a private
// tmux, the stand-in claude (which shows a paste the way Claude Code 2.1.337
// does: up to 3 lines as typed, from 4 lines "[Pasted text #N +K lines]", the
// exact text in its transcript), and a stand-in codex built here.

// userMessages are the user messages in the stand-in claude's transcripts,
// as written.
func userMessages(d *Desk) []string {
	files, _ := filepath.Glob(filepath.Join(d.Home, ".claude", "projects", "*", "*.jsonl"))
	var out []string
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			var e struct {
				Type    string `json:"type"`
				Message struct {
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			}
			var s string
			if json.Unmarshal([]byte(line), &e) == nil && e.Type == "user" && json.Unmarshal(e.Message.Content, &s) == nil {
				out = append(out, s)
			}
		}
	}
	return out
}

// waitMessage waits until the agent's transcript holds text as one user
// message, exactly.
func waitMessage(d *Desk, text string) {
	d.T.Helper()
	d.Wait("the agent's transcript to hold the message exactly", Timeout, func() bool {
		for _, m := range userMessages(d) {
			if m == text {
				return true
			}
		}
		return false
	})
}

// pastedContent is the text inside the pasted_content tags Claude Code wraps
// a long paste in, in its transcript ("\n\n<pasted_content id=\"ID\">\n" +
// text + "\n</pasted_content id=\"ID\">\n"); ok is false for a message not so
// wrapped.
func pastedContent(m string) (string, bool) {
	rest, ok := strings.CutPrefix(m, "\n\n<pasted_content id=\"")
	if !ok {
		return "", false
	}
	id, rest, ok := strings.Cut(rest, "\">\n")
	if !ok || id == "" {
		return "", false
	}
	return strings.CutSuffix(rest, "\n</pasted_content id=\""+id+"\">\n")
}

// waitPasted waits until the agent's transcript holds text as one long paste:
// exactly text inside the pasted_content tags.
func waitPasted(d *Desk, text string) {
	d.T.Helper()
	d.Wait("the agent's transcript to hold the paste exactly", Timeout, func() bool {
		for _, m := range userMessages(d) {
			if got, ok := pastedContent(m); ok && got == text {
				return true
			}
		}
		return false
	})
}

// numberedLines is n lines "line N: " and filler, about width characters each,
// with nothing the cleaning changes.
func numberedLines(n, width int) string {
	var lines []string
	for i := 1; i <= n; i++ {
		head := fmt.Sprintf("line %d: ", i)
		lines = append(lines, head+strings.TrimSpace(strings.Repeat("abc ", max(1, (width-len(head))/4)))) // no trailing space: the cleaning drops it
	}
	return strings.Join(lines, "\n")
}

// Three lines typed with Ctrl+J and Alt+Enter between them arrive in the
// agent as one message with its line breaks, exactly.
func TestReplyThreeLinesArriveExact(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	act(d, pane, name, "r", "the reply box", func(s string) bool { return strings.Contains(s, "Reply to "+name) })
	d.WaitText(pane, "Ctrl+J or Alt+Enter")
	d.Type(pane, "Line one: reply with just OK.")
	d.Keys(pane, "C-j")
	d.Type(pane, "Line two: apples")
	d.Keys(pane, "M-Enter")
	d.Type(pane, "Line three: pears")
	d.WaitScreen(pane, "the three lines in the box", func(s string) bool {
		return strings.Contains(s, "> Line one: reply with just OK.") && strings.Contains(s, "  Line two: apples") && strings.Contains(s, "  Line three: pears")
	})
	d.Keys(pane, "Enter")
	waitMessage(d, "Line one: reply with just OK.\nLine two: apples\nLine three: pears")
	d.WaitText(pane, "Replied to "+name)
}

// Thirty lines, longer than one tmux argument may be, pasted into the box:
// the box keeps the lines and counts the characters, the agent draws its
// stand-in for the paste only a second later (a slow redraw, which Arbor
// waits for), and the message arrives exactly, inside the pasted_content
// tags Claude Code wraps a long paste in.
func TestReplyThirtyLinesArriveExact(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	if err := os.WriteFile(filepath.Join(d.Home, ".fakeclaude", "paste-delay"), []byte("1000"), 0o644); err != nil {
		t.Fatal(err)
	}
	text := numberedLines(30, 300)
	if len(text) <= 8000 {
		t.Fatalf("the message is only %d bytes; it must be longer than one tmux argument", len(text))
	}
	file := filepath.Join(d.Root, "message.txt")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	act(d, pane, name, "r", "the reply box", func(s string) bool { return strings.Contains(s, "Reply to "+name) })
	d.Tmux("load-buffer", "-b", "message", file)
	d.Tmux("paste-buffer", "-p", "-d", "-b", "message", "-t", pane)
	count := fmt.Sprintf("%s of 10,000 characters", groupThousands(len(text)))
	d.WaitScreen(pane, "the end of the paste in the box, and the count", func(s string) bool {
		return strings.Contains(s, "line 30: abc") && !strings.Contains(s, "line 1: abc") && strings.Contains(s, count)
	})
	d.Keys(pane, "Enter")
	waitPasted(d, text)
	d.WaitText(pane, "Replied to "+name)
}

// groupThousands writes n with a comma between thousands, as the box's count.
func groupThousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// pasteChangesTheScreen is a word the stand-in claude answers, when it
// arrives in a paste, by showing that it works while the text stays in its
// box (Enter would still send it): the screen changes between the paste and
// Enter.
const pasteChangesTheScreen = "WORK-ON-PASTE"

// A screen that changes between the paste and Enter: Enter is not pressed,
// the text stays in the agent's box, and the bottom line says so.
func TestReplyScreenChangedAfterThePasteSendsNothing(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	act(d, pane, name, "r", "the reply box", func(s string) bool { return strings.Contains(s, "Reply to "+name) })
	text := "first line\nsecond line " + pasteChangesTheScreen
	d.Type(pane, "first line")
	d.Keys(pane, "C-j")
	d.Type(pane, "second line "+pasteChangesTheScreen)
	d.WaitText(pane, "  second line "+pasteChangesTheScreen)
	d.Keys(pane, "Enter")
	d.WaitText(pane, "The message is sitting unsent in "+name+"'s input box; open the agent to send or clear it")
	_, agent, ok := agentIn(d, name)
	if !ok {
		t.Fatalf("no agent in %s\n%s", name, d.Dump())
	}
	d.WaitText(agent.ID, pasteChangesTheScreen) // still in its box
	time.Sleep(500 * time.Millisecond)
	for _, m := range userMessages(d) {
		if strings.Contains(m, pasteChangesTheScreen) {
			t.Fatalf("the message was sent: %q (the text was %q)\n%s", m, text, d.Dump())
		}
	}
}

// A stand-in codex: it draws Codex's input line ("› "), takes a bracketed
// paste, and writes every line it is sent with Enter, quoted, to the file
// named by its first argument. A line break inside a paste stays in the line,
// so a message sent with its breaks shows them.
const codexStandIn = `package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"unicode/utf8"
)

func main() {
	stty := exec.Command("stty", "raw", "-echo")
	stty.Stdin = os.Stdin
	_ = stty.Run()
	os.Stdout.WriteString("\x1b[?2004h")
	input, pasting := "", false
	draw := func() {
		shown := input
		if shown == "" {
			shown = "Ask Codex to do anything"
		}
		lines := []string{"  OpenAI Codex (stand-in)", "", "› " + strings.ReplaceAll(shown, "\n", "⏎"), "", "  ? for shortcuts"}
		var b strings.Builder
		b.WriteString("\x1b[H")
		for _, l := range lines {
			b.WriteString(l + "\x1b[K\r\n")
		}
		b.WriteString("\x1b[J")
		os.Stdout.WriteString(b.String())
	}
	draw()
	buf := make([]byte, 65536)
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			return
		}
		s := string(buf[:n])
		for len(s) > 0 {
			switch {
			case strings.HasPrefix(s, "\x1b[200~"):
				pasting, s = true, s[6:]
			case strings.HasPrefix(s, "\x1b[201~"):
				pasting, s = false, s[6:]
			case s[0] == '\r' || s[0] == '\n':
				if pasting {
					input += "\n"
				} else if input != "" {
					f, err := os.OpenFile(os.Args[1], os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
					if err == nil {
						fmt.Fprintln(f, strconv.Quote(input))
						f.Close()
					}
					input = ""
				}
				s = s[1:]
			case s[0] == 3:
				return
			default:
				r, size := utf8.DecodeRuneInString(s)
				if r >= 0x20 {
					input += string(r)
				}
				s = s[size:]
			}
		}
		draw()
	}
}
`

// buildCodexStandIn compiles the stand-in codex into dir as "codex", the
// name Arbor knows a Codex agent by.
func buildCodexStandIn(t *testing.T, dir string) string {
	t.Helper()
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte(codexStandIn), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "codex")
	cmd := exec.Command("go", "build", "-o", bin, src)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GO111MODULE=on")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build the stand-in codex: %v\n%s", err, out)
	}
	return bin
}

// A Codex agent: the box says the message goes as one line, and it arrives
// as one line, its breaks turned into spaces.
func TestReplyToCodexArrivesAsOneLine(t *testing.T) {
	d, pane := open(t)
	dir := filepath.Join(d.Root, "codexbin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	codex := buildCodexStandIn(t, dir)
	sent := filepath.Join(d.Root, "codex-sent")
	d.Tmux("new-session", "-d", "-s", "cx", "-c", d.Project, codex, sent)
	waitRow(d, pane, "cx")
	act(d, pane, "cx", "r", "the reply box", func(s string) bool { return strings.Contains(s, "Reply to cx") })
	d.WaitText(pane, "Codex gets one line")
	d.Type(pane, "one")
	d.Keys(pane, "C-j")
	d.Type(pane, "two")
	d.Keys(pane, "C-j")
	d.Type(pane, "three")
	d.WaitText(pane, "  three")
	d.Keys(pane, "Enter")
	want := strconv.Quote("one two three") + "\n"
	d.Wait("the stand-in codex to get one line", Timeout, func() bool {
		data, _ := os.ReadFile(sent)
		return string(data) == want
	})
}

// Shift+Enter, where tmux sends it as a key of its own (its extended-keys
// option set to "always", which tmux applies to the panes made after it),
// starts a new line and sends nothing.
func TestReplyShiftEnterStartsANewLineWhenTmuxSendsIt(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	d.Tmux("new-session", "-d", "-s", "keep", "sleep", "600") // the server, before Arbor's pane
	d.Tmux("set-option", "-s", "extended-keys", "always")
	pane := d.StartArbor("main")
	toList(d, pane)
	name := startAgent(d, pane)
	act(d, pane, name, "r", "the reply box", func(s string) bool { return strings.Contains(s, "Reply to "+name) })
	d.Type(pane, "upper")
	d.WaitText(pane, "> upper") // the box has the word before the key
	d.Keys(pane, "S-Enter")
	d.Type(pane, "lower")
	d.WaitScreen(pane, "two lines in the box", func(s string) bool {
		return strings.Contains(s, "> upper") && strings.Contains(s, "  lower")
	})
	if msgs := userMessages(d); len(msgs) != 0 {
		t.Fatalf("Shift+Enter sent something: %q", msgs)
	}
	d.Keys(pane, "Escape")
}

// Text already in the agent's own box (a draft of the owner's): the reply is
// refused before anything is typed, the draft stays as it was, and the
// bottom line says why.
func TestReplyRefusesWhenTheAgentsBoxHoldsADraft(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	_, agent, ok := agentIn(d, name)
	if !ok {
		t.Fatalf("no agent in %s\n%s", name, d.Dump())
	}
	d.Tmux("send-keys", "-t", agent.ID, "-l", "my own draft")
	d.WaitText(agent.ID, "❯ my own draft")
	act(d, pane, name, "r", "the reply box", func(s string) bool { return strings.Contains(s, "Reply to "+name) })
	d.Type(pane, "reply one")
	d.Keys(pane, "C-j")
	d.Type(pane, "reply two")
	d.WaitText(pane, "  reply two")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "already holds text; open the agent and send or clear it. Your message is back in the box")
	d.WaitScreen(pane, "the message back in Arbor's box", func(s string) bool {
		return strings.Contains(s, "> reply one") && strings.Contains(s, "  reply two")
	})
	d.WaitScreen(agent.ID, "the draft alone in the agent's box", func(s string) bool {
		return strings.Contains(s, "❯ my own draft") && !strings.Contains(s, "reply one")
	})
	if msgs := userMessages(d); len(msgs) != 0 {
		t.Fatalf("something was sent: %q", msgs)
	}
}

// A paste into Arbor's box with a CRLF, a colour, a bell and a terminal
// title in it: the box takes the text cleaned (one break for the CRLF, the
// rest dropped whole), and it arrives so.
func TestReplyPasteIntoTheBoxIsCleaned(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	act(d, pane, name, "r", "the reply box", func(s string) bool { return strings.Contains(s, "Reply to "+name) })
	file := filepath.Join(d.Root, "dirty.txt")
	if err := os.WriteFile(file, []byte("first\r\nsecond \x1b[31mRED\x1b[0m\x07 ok\x1b]0;title\x07"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.Tmux("load-buffer", "-b", "dirty", file)
	d.Tmux("paste-buffer", "-p", "-r", "-d", "-b", "dirty", "-t", pane) // -r: the CRLF arrives as it is
	d.WaitScreen(pane, "the cleaned paste in the box", func(s string) bool {
		return strings.Contains(s, "> first") && strings.Contains(s, "  second RED ok") && !strings.Contains(s, "[31m")
	})
	d.Keys(pane, "Enter")
	waitMessage(d, "first\nsecond RED ok")
}

// Two Arbor windows reply to one agent at once: they take turns (the typing
// lock), the first message arrives, and the other window, which finds the
// agent working on it, typed nothing and has its message back in its box.
func TestReplyFromTwoWindowsAtOnce(t *testing.T) {
	d, a := open(t)
	name := startAgent(d, a)
	b := d.StartArbor("second")
	toList(d, b)
	waitRow(d, b, name, "idle")
	texts := map[string]string{a: "from window A", b: "from window B"}
	for _, pane := range []string{a, b} {
		act(d, pane, name, "r", "the reply box", func(s string) bool { return strings.Contains(s, "Reply to "+name) })
		d.Type(pane, texts[pane])
		d.Keys(pane, "C-j")
		d.Type(pane, "second line")
		d.WaitText(pane, "  second line")
	}
	d.Keys(a, "Enter")
	d.Keys(b, "Enter")
	var sent string
	d.Wait("one of the two messages to arrive", Timeout, func() bool {
		for _, m := range userMessages(d) {
			for _, text := range texts {
				if m == text+"\nsecond line" {
					sent = text
				}
			}
		}
		return sent != ""
	})
	other := a
	if sent == texts[a] {
		other = b
	}
	d.WaitText(other, "Your message is back in the box")
	d.WaitScreen(other, "the other window's message back in its box", func(s string) bool {
		return strings.Contains(s, "> "+texts[other]) && strings.Contains(s, "  second line")
	})
	if msgs := userMessages(d); len(msgs) != 1 {
		t.Fatalf("messages: %q", msgs)
	}
}
