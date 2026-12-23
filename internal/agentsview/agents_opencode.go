package agentsview

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// This file reads an OpenCode agent's state from the bottom of its pane.
//
// The idea in plain words: OpenCode draws a status row under its prompt. While
// its session runs, that row starts with a small spinner followed by "esc
// interrupt"; once the session is idle, the same row shows the session's
// folder and how much of the model's context it uses. When it asks you
// something, the prompt is replaced by a box: a permission request
// ("Permission required", ending in "enter confirm") or a question form
// (ending in "enter ..." and "esc dismiss"). When the free messages run out,
// OpenCode puts the failed prompt back in its box and may open its "Free
// limit reached" offer over the screen, which waits for a choice; with the
// offer closed, or after any other failed turn, the session sits idle with
// its error above the prompt. Arbor looks for these once per poll, the way
// it reads Codex; a screen that shows none of them reads "unknown". They come from OpenCode's own terminal program
// (packages/tui/src at tag v2.4.6, unchanged in v2.5.1):
// component/prompt/index.tsx PromptInterruptStatus and the prompt footer,
// feature-plugins/prompt/footer.tsx, ui/spinner.ts createFrames,
// routes/session/permission.tsx and routes/session/form.tsx,
// component/dialog-go-upsell.tsx, and routes/session/index.tsx
// FreeLimitNotice, ExecutionError and AssistantFooter, and they match what a
// real OpenCode 2.4.6 drew in tmux.

const (
	openCodeInterrupt      = "esc interrupt"
	openCodeInterruptAgain = "esc again to interrupt"
	openCodeSpinnerStill   = "[⋯]"
	openCodeSpinnerRunes   = "■⬝"
	openCodePermission     = "Permission required"
	openCodeAllowOnce      = "Allow once"
	openCodeAlwaysAllow    = "Always allow"
	openCodeRejectOption   = "Reject"
	openCodeFullscreen     = "fullscreen"
	openCodeMinimize       = "minimize"
	openCodeSelect         = "⇆ select"
	openCodeConfirm        = "enter confirm"
	openCodeReject         = "Reject permission"
	openCodeRejectHint     = "Tell OpenCode what to do differently"
	openCodeRejectCancel   = "esc cancel"
	openCodeEnter          = "enter "
	openCodeFormTab        = "⇆ tab"
	openCodeFormSelect     = "↑↓ select"
	openCodeFormScroll     = "↑↓ scroll"
	openCodeFormCopy       = "c copy"
	openCodeFormDismiss    = "esc dismiss"
	openCodeFormClose      = "esc close"
	openCodeBoxBorder      = "┃"
	openCodeRuleCorner     = "╹"
	openCodeRuleFill       = "▀"
	openCodeFolderStarts   = "/~…"
	openCodeEsc            = "esc "
	openCodeUsageSep       = " · "
	openCodeFooterRows     = 2
	openCodeBoxRows        = 18
	openCodeOfferTitle     = "Free limit reached"
	openCodeOfferText      = "You've used today's free messages."
	openCodeOfferKeep      = "don't show again"
	openCodeOfferDismiss   = "dismiss"
	openCodeOfferSubscribe = "subscribe"
	openCodeOfferEsc       = "esc"
	openCodeOfferWidth     = 60
	openCodeOfferTextGap   = 2
	openCodeOfferButton    = 2
	openCodeOfferSpan      = 16
	openCodeErrorStarts    = "Error: "
	openCodeFreeUsedStarts = "You've used today's free messages"
	openCodeTurnSep        = " · "
	openCodeFailedRows     = 8
)

// openCodeFormActions are the words a question form shows after "enter"
// (form.tsx actionLabel).
var openCodeFormActions = []string{"submit", "continue", "I finished", "open link", "done", "edit", "toggle", "confirm"}

// openCodeGap is the gap between two parts of one of OpenCode's key rows.
var openCodeGap = regexp.MustCompile(` {2,}`)

// openCodeUsage is the context usage the status row shows once the session
// has an answer: tokens as Locale.number writes them ("842", "9.9K", "1.2M"),
// then the share of the model's context when the model has a limit.
var openCodeUsage = regexp.MustCompile(`^(\d+|\d+\.\d[KM])( \(\d+%\))?$`)

// OpenCodeScreen works out an OpenCode agent's state from the bottom of its
// screen: "working" while the status row shows the spinner and "esc
// interrupt", "needs you" at a permission request, a question form or the
// free limit offer, "idle" when the status row shows the folder and the
// context usage (openCodeIdle), the folder under a failed turn
// (openCodeFailedIdle), or the folder under an empty prompt box, also before
// the session's first answer (openCodeEmptyIdle). Anything else
// is CodexStarting, which the row shows as "unknown" and which fires nothing. OpenCode's screen
// names no model, so the model is always "".
func OpenCodeScreen(screen string) (CodexState, string) {
	lines := nonBlankTail(screen, codexTailLines)
	footer := lastLines(lines, openCodeFooterRows)
	switch {
	case openCodeWorking(footer):
		return CodexWorking, ""
	case openCodeAsking(lines), openCodeLimitOffer(screen):
		return CodexNeedsYou, ""
	case openCodeIdle(lines), openCodeFailedIdle(lines), openCodeFailureShown(lines, screen), openCodeEmptyIdle(lines, screen), tmuxdesk.OpenCodeHomeIdle(screen):
		return CodexIdle, ""
	}
	return CodexStarting, ""
}

// openCodeWorking reports whether one of lines holds the running status: a
// spinner frame, then "esc interrupt" or "esc again to interrupt".
func openCodeWorking(lines []string) bool {
	for _, line := range lines {
		words := strings.Fields(line)
		for i := 1; i < len(words); i++ {
			rest := strings.Join(words[i:], " ")
			if openCodeSpinner(words[i-1]) && (strings.HasPrefix(rest, openCodeInterrupt) || strings.HasPrefix(rest, openCodeInterruptAgain)) {
				return true
			}
		}
	}
	return false
}

// openCodeSpinner reports whether word is a frame of the prompt's spinner:
// its blocks and dots, or the still mark drawn when animations are off.
func openCodeSpinner(word string) bool {
	if word == openCodeSpinnerStill {
		return true
	}
	return word != "" && strings.Trim(word, openCodeSpinnerRunes) == ""
}

// openCodeAsking reports whether the bottom of the screen is one of
// OpenCode's question boxes: its last line with text, once the rows that hold
// only the box's left border are passed over (the box's padding below its key
// row, and the gap between the two rows of a narrow permission request), must
// be the box's own key row, whole (openCodeKeyRow), with the box's fixed words
// above it. A
// permission request ends in its options and "⇆ select", "enter confirm"
// (on two lines in a narrow pane) under "Permission required"; the rejection
// box ends in "enter confirm", "esc cancel" under "Reject permission"; a
// question form ends in "enter" and one of its own action words, then "esc
// dismiss" or "esc close". Any other row with "enter" and "esc" (the Find
// bar's "enter next", a dialog's "submit enter") is not one of these.
func openCodeAsking(lines []string) bool {
	if len(lines) == 0 {
		return false
	}
	rows := openCodeWithoutBorderRows(lines)
	if len(rows) == 0 {
		return false
	}
	box := lastLines(rows, openCodeBoxRows)
	last, ok := openCodeKeyRow(rows[len(rows)-1])
	if !ok {
		return false
	}
	above := []string{}
	if higher := openCodeWithoutBorderRows(rows[:len(rows)-1]); len(higher) > 0 {
		above, _ = openCodeKeyRow(higher[len(higher)-1])
	}
	switch {
	case openCodePermissionRow(last, above):
		return anyContains(box, len(box), openCodePermission)
	case openCodeRejectRow(last):
		return anyContains(box, len(box), openCodeReject) && anyContains(box, len(box), openCodeRejectHint)
	}
	return openCodeFormRow(last)
}

// openCodeWithoutBorderRows is lines without the lines at its end that hold
// only a box's left border.
func openCodeWithoutBorderRows(lines []string) []string {
	n := len(lines)
	for n > 0 && strings.TrimSpace(lines[n-1]) == openCodeBoxBorder {
		n--
	}
	return lines[:n]
}

// openCodeKeyRow is the parts of a line inside one of OpenCode's boxes: the
// text after the box's left border, split where two or more spaces stand.
func openCodeKeyRow(line string) ([]string, bool) {
	_, inside, ok := strings.Cut(line, openCodeBoxBorder)
	if !ok {
		return nil, false
	}
	var parts []string
	for _, part := range openCodeGap.Split(strings.TrimSpace(inside), -1) {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return parts, len(parts) > 0
}

// openCodePermissionRow reports whether last (and the line above it, in a
// narrow pane) is a permission request's row: "Allow once", maybe "Always
// allow", "Reject", maybe the fullscreen key, "⇆ select", "enter confirm".
func openCodePermissionRow(last, above []string) bool {
	options := func(parts []string) ([]string, bool) {
		if len(parts) == 0 || parts[0] != openCodeAllowOnce {
			return parts, false
		}
		parts = parts[1:]
		if len(parts) > 0 && parts[0] == openCodeAlwaysAllow {
			parts = parts[1:]
		}
		if len(parts) == 0 || parts[0] != openCodeRejectOption {
			return parts, false
		}
		return parts[1:], true
	}
	hints := func(parts []string) bool {
		if len(parts) > 0 && (strings.HasSuffix(parts[0], " "+openCodeFullscreen) || strings.HasSuffix(parts[0], " "+openCodeMinimize)) {
			parts = parts[1:]
		}
		return len(parts) >= 2 && parts[0] == openCodeSelect && parts[1] == openCodeConfirm
	}
	if rest, ok := options(last); ok {
		return hints(rest)
	}
	rest, ok := options(above)
	return ok && len(rest) == 0 && hints(last)
}

// openCodeRejectRow reports whether last ends the rejection box: "enter
// confirm", then "esc cancel", after the reason being typed (or alone in a
// narrow pane).
func openCodeRejectRow(last []string) bool {
	n := len(last)
	return n >= 2 && last[n-2] == openCodeConfirm && last[n-1] == openCodeRejectCancel
}

// openCodeFormRow reports whether last is a question form's key row, whole:
// maybe "⇆ tab", maybe "↑↓ select" or "↑↓ scroll", "enter" and one of the
// form's action words, maybe "c copy", then "esc dismiss" or "esc close"; an
// error the form shows may follow on the same line.
func openCodeFormRow(last []string) bool {
	parts := last
	if len(parts) > 0 && parts[0] == openCodeFormTab {
		parts = parts[1:]
	}
	if len(parts) > 0 && (parts[0] == openCodeFormSelect || parts[0] == openCodeFormScroll) {
		parts = parts[1:]
	}
	action, ok := strings.CutPrefix(firstOf(parts), openCodeEnter)
	if !ok || !slices.Contains(openCodeFormActions, action) {
		return false
	}
	parts = parts[1:]
	if len(parts) > 0 && parts[0] == openCodeFormCopy {
		parts = parts[1:]
	}
	return len(parts) > 0 && (parts[0] == openCodeFormDismiss || parts[0] == openCodeFormClose)
}

// firstOf is the first of parts, "" when there is none.
func firstOf(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	return parts[0]
}

// openCodeIdle reports whether the bottom of the screen is the prompt of an
// idle session: the last line is the status row with the session's folder
// first (a path, maybe shortened, maybe with ":branch") and the context usage
// after it, and above it stand the prompt's bottom rule ("╹▀▀▀") and a row of
// the prompt box. OpenCode draws the folder there only while the session is
// idle (index.tsx footerLocation) and the usage only once the session has an
// answer (footer.tsx), so a running session, a new one and a screen whose
// prompt is hidden all read "running".
func openCodeIdle(lines []string) bool {
	idle, usage := openCodeIdleStatus(lines)
	return idle && usage
}

// openCodeIdleStatus reports whether the bottom of the screen is the prompt
// of an idle session (its folder on the status row, under the prompt's
// bottom rule and a row of the prompt box), and whether that row shows the
// context usage too.
func openCodeIdleStatus(lines []string) (idle, usage bool) {
	n := len(lines)
	if n < 3 || !strings.HasPrefix(strings.TrimSpace(lines[n-3]), openCodeBoxBorder) || !openCodeRule(lines[n-2]) {
		return false, false
	}
	parts := openCodeGap.Split(strings.TrimSpace(lines[n-1]), -1)
	if len(parts) < 2 || !strings.ContainsAny(firstRune(parts[0]), openCodeFolderStarts) {
		return false, false
	}
	for _, part := range parts[1:] {
		if strings.HasPrefix(part, openCodeEsc) {
			return false, false
		}
		for _, item := range strings.Split(part, openCodeUsageSep) {
			usage = usage || openCodeUsage.MatchString(item)
		}
	}
	return true, usage
}

// openCodeEmptyIdle reports whether the bottom of the screen is the prompt of
// an idle session (openCodeIdleStatus, its status row the last line) whose
// box is empty, the way r finds it (tmuxdesk.OpenCodeIdleAtEmptyBox), with or
// without an answer yet.
func openCodeEmptyIdle(lines []string, screen string) bool {
	idle, _ := openCodeIdleStatus(lines)
	return idle && tmuxdesk.OpenCodeIdleAtEmptyBox(screen)
}

// openCodeFailedIdle reports whether the bottom of the screen is an idle
// session whose last turn failed before any answer: the status row shows the
// folder with no usage (openCodeIdleStatus), and right above the prompt box
// stand the failed turn's error ("Error: ...", ExecutionError and
// AssistantFooter, or the free limit notice "You've used today's free
// messages.", FreeLimitNotice) and under it the turn's footer ("Build ·
// <model> · <time>", AssistantFooter), which OpenCode draws only once a turn
// has ended (routes/session/rows.ts). The prompt it put back in the box may
// still be there.
func openCodeFailedIdle(lines []string) bool {
	idle, _ := openCodeIdleStatus(lines)
	if !idle {
		return false
	}
	above := len(lines) - 3
	for above >= 0 && strings.HasPrefix(lines[above], openCodeBoxBorder) {
		above--
	}
	footer := false
	for i := above; i >= 0 && i > above-openCodeFailedRows; i-- {
		line := lines[i]
		switch {
		case strings.HasPrefix(line, openCodeBoxBorder):
			return false
		case strings.HasPrefix(line, openCodeErrorStarts), strings.HasPrefix(line, openCodeFreeUsedStarts):
			return footer
		case openCodeTurnFooter(line):
			footer = true
		}
	}
	return false
}

// openCodeTurnFooter reports whether line is a turn's footer: the agent's
// name, one word, then " · " and the model.
func openCodeTurnFooter(line string) bool {
	agent, _, ok := strings.Cut(line, openCodeTurnSep)
	return ok && agent != "" && !strings.Contains(agent, " ")
}

// openCodeLimitOffer reports whether OpenCode's "Free limit reached" offer
// is open over the screen (component/dialog-go-upsell.tsx in its dialog,
// ui/dialog.tsx), read by the offer's own layout, so the same words in the
// conversation do not count: the title row, with "esc" after the title on
// the same row within the dialog's width; one or two rows under it (one when
// the pane is short), starting in the title's column, "You've used today's
// free messages."; and a few rows further down its choices, two columns in
// from the title (each choice is a button with two cells of padding): "don't
// show again", then "dismiss" and "subscribe", on the same row or, in a pane
// narrower than 52 columns, on the two rows under it. It opens by itself when
// a prompt fails on the free limit and stays until it is answered.
func openCodeLimitOffer(screen string) bool {
	rows := strings.Split(screen, "\n")
	for i, row := range rows {
		col, ok := openCodeOfferTitleAt(row)
		if !ok {
			continue
		}
		for gap := 1; gap <= openCodeOfferTextGap && i+gap < len(rows); gap++ {
			if openCodeColumnOf(rows[i+gap], openCodeOfferText) == col && openCodeOfferChoices(rows, i+gap+1, col+openCodeOfferButton) {
				return true
			}
		}
	}
	return false
}

// openCodeOfferTitleAt is the column of the offer's title on row, when "esc"
// stands after it, apart, within the dialog's width.
func openCodeOfferTitleAt(row string) (int, bool) {
	col := openCodeColumnOf(row, openCodeOfferTitle)
	if col < 0 {
		return 0, false
	}
	rest := []rune(row)[col+utf8.RuneCountInString(openCodeOfferTitle):]
	rest = rest[:min(len(rest), openCodeOfferWidth)]
	return col, slices.Contains(strings.Fields(string(rest)), openCodeOfferEsc)
}

// openCodeOfferChoices reports whether the offer's choices stand within a
// few rows from row from, "don't show again" starting at col.
func openCodeOfferChoices(rows []string, from, col int) bool {
	for i := from; i < len(rows) && i < from+openCodeOfferSpan; i++ {
		if openCodeColumnOf(rows[i], openCodeOfferKeep) != col {
			continue
		}
		after := string([]rune(rows[i])[col+utf8.RuneCountInString(openCodeOfferKeep):])
		if dismiss := strings.Index(after, openCodeOfferDismiss); dismiss >= 0 && strings.Contains(after[dismiss:], openCodeOfferSubscribe) {
			return true
		}
		return i+2 < len(rows) && openCodeColumnOf(rows[i+1], openCodeOfferDismiss) == col && openCodeColumnOf(rows[i+2], openCodeOfferSubscribe) == col
	}
	return false
}

// openCodeColumnOf is the column where text starts on row, -1 when it is not
// there.
func openCodeColumnOf(row, text string) int {
	at := strings.Index(row, text)
	if at < 0 {
		return -1
	}
	return utf8.RuneCountInString(row[:at])
}

// openCodeRule reports whether line starts with the prompt's bottom rule.
func openCodeRule(line string) bool {
	fill, ok := strings.CutPrefix(firstOf(openCodeGap.Split(strings.TrimSpace(line), -1)), openCodeRuleCorner)
	return ok && fill != "" && strings.Trim(fill, openCodeRuleFill) == ""
}

// firstRune is the first character of s, "" when s is empty.
func firstRune(s string) string {
	for _, r := range s {
		return string(r)
	}
	return ""
}

// countsScreen reports whether the states k's screen reader (screenReaders)
// finds count on its row, in Recent, in the tree and in the events: Arbor reads
// its screen with that reader (the row's State) and counts it in needs you
// and the notifications (its Notify rule). Codex has its own path and is not
// one of these.
func countsScreen(k programs.Kind) bool {
	return screenReaderOf(k.Program) != nil && k.Allows(programs.Notify)
}

// ReadsScreenStates reports whether the agents of the program a runtime word
// names show the states a screen reader finds (countsScreen), so that
// "running" (or "unknown" on an OpenCode row) means Arbor could not read the
// screen.
func ReadsScreenStates(runtime string) bool { return countsScreen(programs.ByRuntime(runtime)) }

// screenState puts what k's screen reader found on row, when its states
// count (countsScreen): needs you, working or idle. Anything else keeps the
// word the row began with.
func screenState(row *Row, k programs.Kind, state CodexState) {
	if !countsScreen(k) {
		return
	}
	switch state {
	case CodexNeedsYou:
		row.State, row.Warn, row.Rank = string(CodexNeedsYou), true, RankNeedsYou
	case CodexWorking:
		row.State = string(CodexWorking)
	case CodexIdle:
		row.State, row.Rank = string(CodexIdle), RankIdle
	case CodexStarting:
	}
}
