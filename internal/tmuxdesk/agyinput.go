package tmuxdesk

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	antigravityIdleMark = "? for shortcuts"
	antigravityBusyMark = "esc to cancel"
	antigravityNavigate = "↑/↓ Navigate"
	antigravityPrompt   = ">"
	antigravityNotice   = "┃"
	// AntigravityAskingWhy is why a reply to an Antigravity agent that asks
	// something is refused: Arbor never answers its questions by typing.
	AntigravityAskingWhy = "It's asking a question; answer it in its pane"
	antigravityNoBoxWhy  = "Antigravity is not showing its input box"
)

// antigravityPlaceholder is the hint Antigravity shows in its empty box: the
// agent mode and how to change it ("Accept-edits mode: file edits
// auto-approved (shift+tab to cycle)", seen on Antigravity CLI 1.5.29).
var antigravityPlaceholder = regexp.MustCompile(`^[A-Z][A-Za-z-]* mode: .*\(shift\+tab to cycle\)$`)

// antigravityBox is Antigravity's input box on a screen's lines (cleanLines):
// the last line is its status row, the line right above it a rule of ─ only
// from the first column, and the box is the rows between that rule and the
// nearest such rule above it, the first of them starting with "> ". top is
// false for a box taller than the screen, whose top rule and "> " are out of
// sight: its rows are then every row above the bottom rule. found is false
// when the bottom of the screen is not drawn that way.
func antigravityBox(lines []string) (rows []string, top, found bool) {
	n := len(lines)
	if n < 2 || !plainRule(lines[n-2]) {
		return nil, false, false
	}
	at := -1
	for i := n - 3; i >= 0; i-- {
		if plainRule(lines[i]) {
			at = i
			break
		}
	}
	rows = lines[at+1 : n-2]
	if at < 0 {
		return rows, false, len(rows) > 0
	}
	if len(rows) == 0 {
		return nil, false, false
	}
	first := strings.TrimSpace(rows[0])
	if first != antigravityPrompt && !strings.HasPrefix(first, antigravityPrompt+" ") {
		return nil, false, false
	}
	out := append([]string{strings.TrimPrefix(first, antigravityPrompt)}, rows[1:]...)
	return out, true, true
}

// antigravityTyped is the text of the box's rows, white space left out, ""
// when it shows only Antigravity's placeholder.
func antigravityTyped(rows []string) string {
	joined := make([]string, len(rows))
	for i, r := range rows {
		joined[i] = strings.TrimSpace(r)
	}
	text := strings.TrimSpace(strings.Join(joined, " "))
	if antigravityPlaceholder.MatchString(text) {
		return ""
	}
	return noSpace(text)
}

// antigravityAsks reports whether the bottom of the screen is Antigravity's
// numbered question: its "↑/↓ Navigate" line right above a status row that is
// not the idle one.
func antigravityAsks(lines []string) bool {
	n := len(lines)
	return n >= 2 && !strings.HasPrefix(lines[n-1], antigravityIdleMark) && strings.HasPrefix(strings.TrimSpace(lines[n-2]), antigravityNavigate)
}

func antigravityHoldsCommand(lines []string) bool {
	_, ok := antigravityCommand(lines)
	return ok
}

func antigravityCommand(lines []string) (string, bool) {
	typed, at := antigravityCommandAt(lines)
	return typed, at >= 0
}

func antigravityCommandAt(lines []string) (typed string, at int) {
	if !antigravityAsks(lines) {
		return "", -1
	}
	for i := len(lines) - 3; i > 1; i-- {
		if plainRule(lines[i]) {
			typed, ok := strings.CutPrefix(strings.TrimSpace(lines[i-1]), antigravityPrompt+" ")
			if ok && strings.HasPrefix(typed, "/") && plainRule(lines[i-2]) {
				return typed, i - 1
			}
			break
		}
	}
	return "", -1
}

func antigravityBoxEnd(lines []string) int {
	if _, at := antigravityCommandAt(lines); at >= 0 {
		return at
	}
	if _, top, found := antigravityBox(lines); !found || !top {
		return -1
	}
	return len(lines) - 3
}

// antigravityAtBox reports whether Antigravity sits at its box with text in
// it or none: a status row under the box's bottom rule that is not the
// working one, and no question on screen. Once text is typed, the status row
// drops its "? for shortcuts" and shows only the mode, model and effort.
func antigravityAtBox(lines []string) bool {
	n := len(lines)
	return n >= 2 && plainRule(lines[n-2]) && strings.TrimSpace(lines[n-1]) != "" &&
		!strings.HasPrefix(strings.TrimSpace(lines[n-1]), antigravityBusyMark) && !antigravityAsks(lines)
}

// AntigravityReadiness is ReplyReadiness for an Antigravity agent's screen:
// Ready when it sits at its box with the whole box in sight (both rules and
// its "> "; text already in the box is refused before a paste, pasteReply),
// NotReadyAsking for one of its numbered questions (answered in its pane,
// never by Arbor), NotReadyWorking while it works ("esc to cancel" on its
// status row), else NotReadyNoInput.
func AntigravityReadiness(screen string) (NotReady, string) {
	lines := cleanLines(screen)
	switch {
	case antigravityHoldsCommand(lines):
		return NotReadyNoInput, BoxHeldWhy
	case antigravityAsks(lines):
		return NotReadyAsking, AntigravityAskingWhy
	case len(lines) > 0 && strings.HasPrefix(lines[len(lines)-1], antigravityBusyMark):
		return NotReadyWorking, WorkingWhy + WorkingAdvice
	case !antigravityAtBox(lines):
		return NotReadyNoInput, antigravityNoBoxWhy
	}
	if _, top, found := antigravityBox(lines); !found || !top {
		return NotReadyNoInput, antigravityNoBoxWhy
	}
	return Ready, ""
}

// antigravityPasted reports whether Antigravity's box shows text as it was
// pasted, with the agent still at its box (antigravityAtBox): the box's text,
// white space left out, is the whole text, or, only when the box's top is out
// of sight (a box that grew past the top of the pane), a part of it of at least
// 20 characters. Anything else in the box (a draft it joined, a stand-in for
// the paste) is not the text; a draft is refused before the paste (pasteReply).
func antigravityPasted(screen, text string) bool {
	lines := cleanLines(screen)
	if !antigravityAtBox(lines) {
		return false
	}
	rows, top, found := antigravityBox(lines)
	if !found {
		return false
	}
	got, want := antigravityTyped(rows), noSpace(text)
	return got != "" && (got == want || !top && strings.Contains(want, got) && utf8.RuneCountInString(got) >= 20)
}

// AntigravityInputText reads Antigravity's input box from a styled capture
// (capture-pane -e): the text typed in it, "" when it shows only its
// placeholder (drawn dim, or the agent mode's hint). found is false when the
// screen shows no whole box.
func AntigravityInputText(styled string) (typed string, found bool) {
	lines := strings.Split(strings.TrimRight(styled, "\n"), "\n")
	var sgr sgrState
	plain := make([]string, 0, len(lines))
	bright := make([]string, 0, len(lines))
	for _, l := range lines {
		var p, b strings.Builder
		for _, c := range sgr.cells(l) {
			p.WriteRune(c.r)
			if c.dim {
				b.WriteRune(' ')
			} else {
				b.WriteRune(c.r)
			}
		}
		if strings.TrimSpace(p.String()) == "" {
			continue
		}
		plain = append(plain, strings.TrimRight(p.String(), " "))
		bright = append(bright, strings.TrimRight(b.String(), " "))
	}
	rows, top, ok := antigravityBox(plain)
	if !ok || !top {
		return "", false
	}
	if antigravityTyped(rows) == "" {
		return "", true
	}
	start := len(plain) - 2 - len(rows)
	shown := append([]string(nil), bright[start:len(plain)-2]...)
	shown[0] = strings.TrimPrefix(strings.TrimSpace(shown[0]), antigravityPrompt)
	return antigravityTyped(shown), true
}

// AntigravityAnswer is what Antigravity's screen shows between the last
// message sent to it (its line starts with "> ") and its input box, one line
// each, with the mark it puts before its own steps ("●") taken off: its
// answer to that message so far. "" when the screen shows no whole box or no
// message sent above it.
func AntigravityAnswer(screen string) string {
	lines := cleanLines(screen)
	rows, top, found := antigravityBox(lines)
	if !found || !top {
		return ""
	}
	above := lines[:len(lines)-3-len(rows)]
	from := antigravityLastMessage(above)
	if from < 0 {
		return ""
	}
	return antigravitySaid(above[from+1:])
}

func antigravityLastMessage(above []string) int {
	for i := len(above) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(above[i]); t == antigravityPrompt || strings.HasPrefix(t, antigravityPrompt+" ") {
			return i
		}
	}
	return -1
}

func antigravitySaid(lines []string) string {
	var out []string
	for _, l := range lines {
		out = append(out, strings.TrimLeft(l, " ●"))
	}
	return strings.Join(out, "\n")
}

var antigravityBanner = regexp.MustCompile(`^[\s▀▄]*Antigravity CLI \d+(\.\d+)*$`)

func AntigravityLastAnswer(screen string) string {
	lines := cleanLines(screen)
	rows, top, found := antigravityBox(lines)
	if !found || !top {
		return ""
	}
	above := lines[:len(lines)-3-len(rows)]
	since := above[antigravityLastMessage(above)+1:]
	if slices.ContainsFunc(since, antigravityBanner.MatchString) {
		return ""
	}
	for n := len(since); n > 0; n = len(since) {
		if last := strings.TrimSpace(since[n-1]); last != "" && !strings.HasPrefix(last, antigravityNotice) {
			break
		}
		since = since[:n-1]
	}
	return strings.TrimSpace(antigravitySaid(since))
}
