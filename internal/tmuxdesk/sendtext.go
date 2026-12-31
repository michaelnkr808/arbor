package tmuxdesk

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// This file types a message into a pane.
//
// The idea in plain words: the Codex CLI has no flag for a system prompt, so
// Arbor starts it and then types the role's prompt into its input box, as the
// first message. Typing into a pane is risky when the pane is showing
// something else (an update notice, a "do you trust this folder?" question):
// the text would answer that question. So the text is only typed when the
// input box (Codex's composer line, which starts with "›") is on screen.

const (
	// MaxSendBytes caps how much text one tmux command carries as an argument,
	// in bytes: SendText's send-keys, and a reply's set-buffer (a longer
	// message of the reply box goes through load-buffer's standard input
	// instead, answer.go). tmux 3.6b refuses a command of about 9,900 bytes
	// ("command too long"), so 8,000 leaves room for the rest of the command.
	MaxSendBytes = 8000
	// composerLines is how many lines up from the bottom the composer is
	// looked for.
	composerLines = 6
	// composerMark starts Codex's input line.
	composerMark     = "›"
	codexPlaceholder = "Ask Codex to do anything"
)

// ErrComposerNotShown means the pane never showed Codex's input line in time,
// so nothing was typed: something else (an update or trust screen) is
// probably waiting for an answer.
var ErrComposerNotShown = errors.New("codex is not showing its input line")

// blockers are words of the screens that can appear before the input line
// and that also use "›" to mark a menu choice. While one is on the screen the
// input line is not ready, even if a "›" is visible. They are words of a
// question or a menu, not of a notice: a skipped update banner stays on the
// screen above the input line and must not block it (seen on a real Codex).
var blockers = []string{"Press enter to continue", "enter continue", "Do you trust", "Update now", "Press enter to confirm"}

// menuChoice matches a "›" line that is a numbered menu choice ("› 1. Yes"),
// which is a question's selection, not the input line.
var menuChoice = regexp.MustCompile(`^›\s+\d+\.`)

// CleanSendText prepares text for SendText: control, hidden and invisible
// characters (the same filter as CleanReply) are dropped
// (an escape or a stray tab must not reach the terminal as a key), a line
// break becomes a space so it cannot press Enter early, runs of spaces are
// squeezed, and the result is cut to MaxSendBytes bytes (never in the middle
// of a character).
func CleanSendText(text string) string {
	cleaned, _ := CleanSendTextCut(text)
	return cleaned
}

// CleanSendTextCut is CleanSendText that also says whether text was dropped
// because of the cap.
func CleanPromptLinesCut(text string) (cleaned string, cut bool) {
	var lines []string
	size, blank := 0, true
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line, over := CleanSendTextCut(raw)
		cut = cut || over
		if line == "" {
			blank = true
			continue
		}
		sep := 0
		if len(lines) > 0 {
			sep = 1
			if blank {
				sep = 2
			}
		}
		blank = false
		room := MaxSendBytes - size - sep
		if room <= 0 {
			cut = true
			break
		}
		if len(line) > room {
			end := 0
			for i := range line {
				if i > room {
					break
				}
				end = i
			}
			line, cut = strings.TrimRight(line[:end], " "), true
		}
		if line == "" {
			break
		}
		if sep == 2 {
			lines = append(lines, "")
		}
		lines = append(lines, line)
		size += sep + len(line)
		if cut {
			break
		}
	}
	return strings.Join(lines, "\n"), cut
}

func CleanSendTextCut(text string) (cleaned string, cut bool) {
	return cleanSendUpTo(text, MaxSendBytes)
}

func cleanSendUpTo(text string, most int) (cleaned string, cut bool) {
	var b strings.Builder
	lastSpace := true // so the text does not start with a space
	for _, r := range text {
		if unicode.IsSpace(r) { // same as CleanReply: line breaks, tabs, U+2028/2029, nbsp
			r = ' '
		}
		if hiddenRune(r) {
			continue
		}
		if r == ' ' {
			if lastSpace {
				continue
			}
			lastSpace = true
		} else {
			lastSpace = false
		}
		if b.Len()+utf8.RuneLen(r) > most {
			cut = true
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimRight(b.String(), " "), cut
}

// SendText types text into one pane (named by its id, such as "%12") and
// presses Enter. The text goes in literally (send-keys -l), so a word like
// "Enter" in it is not taken for a key. It is cleaned first (CleanSendText);
// text that is empty after cleaning sends nothing.
func (d *Desk) SendText(ctx context.Context, paneID, text string) error {
	if !paneIDPattern.MatchString(paneID) {
		return errors.New("not a pane id Arbor can type into: " + paneID)
	}
	text = CleanSendText(text)
	if text == "" {
		return errors.New("nothing to send")
	}
	// tmux reads a trailing ";" as the end of a command, so it is sent as "\;".
	if strings.HasSuffix(text, ";") {
		text = strings.TrimSuffix(text, ";") + `\;`
	}
	// "--" ends the options, so text that starts with "-" is not a flag.
	if _, err := d.tmux(ctx, d.Timeout, "send-keys", "-t", paneID, "-l", "--", text); err != nil {
		return err
	}
	if !sleepCtx(ctx, d.EnterDelay) { // let the burst of typing end first
		return ctx.Err()
	}
	_, err := d.tmux(ctx, d.Timeout, "send-keys", "-t", paneID, "Enter")
	return err
}

// ComposerVisible reports whether a screen shows Codex's input line near the
// bottom, with none of the screens that come before it.
func ComposerVisible(screen string) bool { return composerVisibleIn(screen, composerLines) }

// composerVisibleIn is ComposerVisible with the input line looked for in the
// bottom window lines (at least composerLines): Codex's box grows with the
// text in it, and its "›" stays on the box's first row.
func composerVisibleIn(screen string, window int) bool {
	var lines []string
	for _, line := range strings.Split(screen, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	for _, line := range lines[max(0, len(lines)-2*composerLines):] {
		for _, word := range blockers {
			if strings.Contains(line, word) {
				return false
			}
		}
	}
	for _, line := range lines[max(0, len(lines)-max(composerLines, window)):] {
		if strings.HasPrefix(line, composerMark) && !menuChoice.MatchString(line) {
			return true
		}
	}
	return false
}

// SendFirstMessage waits for Codex's input line in the Codex pane of the
// session, then types text there. It first waits d.SettleDelay (Codex needs a
// moment to draw), then looks at the pane every d.PollEvery until the input
// line shows with nothing typed in it, or wait has passed. When it never
// shows, nothing is typed and the error is ErrComposerNotShown; when it shows
// but always holds text, ErrBoxNotEmpty; in copy mode, ErrPaneInMode.
func (d *Desk) SendFirstMessage(ctx context.Context, session, text string, wait time.Duration) error {
	if !sleepCtx(ctx, d.SettleDelay) {
		return ctx.Err()
	}
	pane, err := d.codexPaneOf(ctx, session)
	if err != nil {
		return err
	}
	target := Target{PaneID: pane, Session: session}
	// The same refusal as for replies: never Arbor's own pane.
	if err := d.checkTarget(ctx, target, programs.ByProgram(ProgramCodex)); err != nil {
		return err
	}
	deadline := time.Now().Add(wait)
	for {
		styled, err := d.CapturePaneStyled(ctx, pane, 20)
		if err != nil {
			return err
		}
		refused := ErrComposerNotShown
		if ComposerVisible(plainOf(styled)) {
			in, err := d.PaneInMode(ctx, pane)
			switch typed, found := CodexInputText(styled); {
			case err == nil && in:
				refused = ErrPaneInMode
			case found && typed != "" && typed != codexPlaceholder:
				refused = ErrBoxNotEmpty
			case found:
				refused = nil
			}
		}
		if refused == nil {
			k := programs.ByProgram(ProgramCodex)
			pid, name, err := d.checkedAgent(ctx, target, k)
			if err != nil {
				return err
			}
			if pid, err = d.firstReader(ctx, target, k, pid, name); err != nil {
				return err
			}
			return d.typeGuarded(ctx, target, k, pid, name, text)
		}
		if !time.Now().Before(deadline) {
			return refused
		}
		if !sleepCtx(ctx, d.PollEvery) {
			return ctx.Err()
		}
	}
}

func (d *Desk) firstReader(ctx context.Context, t Target, k programs.Kind, pid int, name string) (int, error) {
	at, err := d.readerNow(ctx, t, k, pid)
	if err != nil || at.pid > 1 {
		return at.pid, err
	}
	if at.unread {
		return 0, ErrProcessUnread
	}
	own, err := d.PanePID(ctx, t.PaneID)
	switch {
	case err != nil && !errors.Is(err, errNoPaneProcess):
		return 0, err
	case name != k.Process():
		return 0, ErrAgentNotTold
	}
	return own, nil
}

var ErrAgentNotTold error = closerCause{"Arbor can't tell which process in the pane is the agent; nothing was typed", ErrProcessUnread}

var ErrNotAtRest = errors.New("the agent is not idle at an empty input box; nothing was typed")

func (d *Desk) TypeFirstReply(ctx context.Context, t Target, program, text string, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	for {
		_, err := d.ReplyMessage(ctx, t, program, text)
		switch {
		case err == nil || errors.Is(err, ErrPasteTried):
			return err
		case errors.Is(err, ErrScreenChanged):
			err = ErrNotAtRest
		case !errors.Is(err, ErrPaneInMode) && !errors.Is(err, ErrBoxNotEmpty):
			return err
		}
		if !time.Now().Before(deadline) {
			return err
		}
		if !sleepCtx(ctx, d.PollEvery) {
			return ctx.Err()
		}
	}
}

func beforePaste(ctx context.Context) error {
	if f, ok := ctx.Value(beforePasteKey{}).(func() error); ok && f != nil {
		return f()
	}
	return nil
}

// FirstMessageSize is how many bytes of text TypeFirstMessage would type:
// counted after the cleaning SendText does, with nothing cut.
func FirstMessageSize(text string) int {
	return len(CleanSendTextWhole(text))
}

// CleanSendTextWhole is CleanSendText with nothing cut.
func CleanSendTextWhole(text string) string {
	whole, _ := cleanSendUpTo(text, math.MaxInt)
	return whole
}

// FirstMessageTooLong is the TooLongError of a first message TypeFirstMessage
// would type into an agent of program, nil when it fits whole.
func FirstMessageTooLong(program, text string) *TooLongError {
	if size := FirstMessageSize(text); size > MaxSendBytes {
		return &TooLongError{Program: program, Size: size, Most: MaxSendBytes, First: true}
	}
	return nil
}

func (d *Desk) TypeFirstMessage(ctx context.Context, t Target, text string) error {
	if e := FirstMessageTooLong(ProgramCodex, text); e != nil {
		return e
	}
	k := programs.ByProgram(ProgramCodex)
	pid, name, err := d.checkedAgent(ctx, t, k)
	if err != nil {
		return err
	}
	if in, err := d.PaneInMode(ctx, t.PaneID); err != nil {
		return err
	} else if in {
		return ErrPaneInMode
	}
	styled, err := d.CapturePaneStyled(ctx, t.PaneID, 60)
	if err != nil {
		return err
	}
	if ok, _ := ReplyReady(plainOf(styled), ProgramCodex); !ok {
		return ErrScreenChanged
	}
	switch typed, found := CodexInputText(styled); {
	case !found:
		return ErrScreenChanged
	case typed != "":
		return ErrBoxNotEmpty
	}
	if pid, err = d.readsKeys(ctx, t, k, pid); err != nil {
		return err
	}
	return d.typeGuarded(ctx, t, k, pid, name, text)
}

func (d *Desk) typeGuarded(ctx context.Context, t Target, k programs.Kind, pid int, name, text string) error {
	if pid <= 1 && !safeName.MatchString(name) {
		return ErrAgentNotTold
	}
	if err := beforePaste(ctx); err != nil {
		return err
	}
	g := agentGuard{pane: t.PaneID, token: replyToken(), pid: pid, name: name, front: true, typed: true}
	return d.paneEndedOr(ctx, t.PaneID, d.typeChecked(ctx, t, k, g, CleanSendText(text)))
}

func (d *Desk) typeChecked(ctx context.Context, t Target, k programs.Kind, g agentGuard, text string) error {
	if text == "" {
		return errors.New("nothing to send")
	}
	if err := d.paste(ctx, g, text); errors.Is(err, errPasteRefused) {
		return d.whyRefused(ctx, t, k)
	} else if err != nil {
		return pasteTried{err}
	}
	if !sleepCtx(ctx, d.EnterDelay) {
		return pasteTried{ctx.Err()}
	}
	if err := d.enter(ctx, g); errors.Is(err, errEnterRefused) {
		styled, _ := d.CapturePaneStyled(ctx, t.PaneID, answerLines)
		typed, _ := CodexInputText(styled)
		return d.notTaken(ctx, t, g, lastRow(plainOf(styled)), text, typed != "", ErrScreenChanged)
	} else if err != nil {
		return pasteTried{err}
	}
	return nil
}

// codexPaneOf finds the id of the codex pane of a session.
func (d *Desk) codexPaneOf(ctx context.Context, session string) (string, error) {
	panes, err := d.CodexPanes(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range panes {
		if p.Session == session {
			return p.PaneID, nil
		}
	}
	return "", errors.New("no codex pane in session " + session)
}

// sleepCtx waits for d, or until ctx ends. It returns false when ctx ended.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
