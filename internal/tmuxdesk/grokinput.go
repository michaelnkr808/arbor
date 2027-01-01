package tmuxdesk

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

const (
	grokPrompt       = "❯"
	grokBoxTop       = "╭"
	grokBoxTopEnd    = "╮"
	grokBoxSide      = "│"
	grokBoxBottom    = "╰"
	grokBoxBottomEnd = "╯"
	grokModelSep     = " · "
	grokStop         = "[stop]"
	grokWaiting      = "◎"
	grokWaitingWords = "send a message to interrupt"
	grokTrustAsk     = "Do you trust the contents of this directory?"
	grokFocusHint    = "Space:prompt"
	grokQueueHint    = "Enter:queue"
	grokNewline      = ":newline"
	grokStandInWords = "[Pasted: "
	grokStandInLines = 4
	GrokAsksWhy      = "Grok Build is asking a question"
	GrokQuestion     = grokTrustAsk
	GrokApprovalAsk  = "Grok Build asks for your permission"
	grokPlaceholder  = "Build anything"
	grokModeHint     = "Shift+Tab:mode"
	grokSendHint     = "Enter:send"
	grokArchiveHint  = "Ctrl+x:archive"
	grokDashboard    = "Ctrl+\\:dashboard"
	GrokWorkingWhy   = "Grok Build is working"
	GrokDraftWhy     = "it has a draft in its box"
	GrokUnreadWhy    = "Arbor can't read Grok Build's screen as idle at an empty box"
	GrokMenuWhy      = "a list is open over Grok Build's box, which already holds text; open the agent and send or clear it"
	GrokUnfocusedWhy = "Grok Build's box is not focused"
	GrokNotIdleWhy   = "it can't read Grok Build's screen as idle"
	GrokLimitWhy     = "Grok Build has reached its usage limit"
	grokLimitInWay   = GrokLimitWhy + ", and its usage limit card is in the way"
	grokLimitDismiss = "Shift+x:dismiss"
	grokLimitSubmit  = "Enter:submit"
	grokLimitKey     = "X"
	grokWorkedFor    = "Worked for "
	grokPlanWaits    = "Waiting for plan approval"
	HeldByQuestion   = "it is asking a question"
	HeldByDraft      = "something is already typed in its input box"
)

var grokEmptyIdleHints = []string{grokModeHint, grokArchiveHint, "Ctrl+x:shortcuts"}

var grokIdleHints = []string{grokModeHint, grokArchiveHint, "Ctrl+x:shortcuts", grokSendHint}

var grokClock = regexp.MustCompile(`\s{2,}\d{1,2}:\d{2}( [AP]M)?$`)

var grokLimitTitle = regexp.MustCompile(`^Weekly usage limit reached\.(?: It resets in [^.]+\.)?$`)

var grokLimitChoices = regexp.MustCompile(`^1 \([○●]\) Upgrade Plan\n2 \([○●]\) Try Again(?: {2,}\S.*)?$`)

var grokHint = regexp.MustCompile(`^[A-Za-z][A-Za-z+]*:[a-z]`)

type grokBox struct {
	rows        []string
	top, bottom int
	model       string
}

func grokFooterHints(line string) []string {
	var hints []string
	for _, part := range strings.Split(line, grokBoxSide) {
		if f := strings.Fields(part); len(f) > 0 && grokHint.MatchString(f[0]) {
			hints = append(hints, f[0])
		}
	}
	return hints
}

func grokBoxRow(line string, col int) (string, bool) {
	if indentOf(line) != col {
		return "", false
	}
	inner, ok := strings.CutPrefix(strings.TrimSpace(line), grokBoxSide)
	if !ok {
		return "", false
	}
	inner, ok = strings.CutSuffix(inner, grokBoxSide)
	return inner, ok
}

func grokEdge(line, start, end string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, start) && strings.HasSuffix(t, end) && utf8.RuneCountInString(t) >= 8
}

func readGrokBox(lines []string) (grokBox, bool) {
	n := len(lines)
	if n < 4 || !grokEdge(lines[n-2], grokBoxBottom, grokBoxBottomEnd) {
		return grokBox{}, false
	}
	col := indentOf(lines[n-2])
	b := grokBox{bottom: n - 2, top: -1}
	for i := n - 3; i >= 0; i-- {
		if indentOf(lines[i]) == col && grokEdge(lines[i], grokBoxTop, grokBoxTopEnd) {
			b.top = i
			break
		}
		row, ok := grokBoxRow(lines[i], col)
		if !ok {
			return grokBox{}, false
		}
		b.rows = append([]string{row}, b.rows...)
	}
	if b.top < 0 || len(b.rows) == 0 {
		return grokBox{}, false
	}
	first := strings.TrimSpace(b.rows[0])
	if first != grokPrompt && !strings.HasPrefix(first, grokPrompt+" ") {
		return grokBox{}, false
	}
	b.rows[0] = strings.TrimPrefix(first, grokPrompt)
	label := strings.Trim(strings.TrimSpace(lines[n-2]), grokBoxBottom+grokBoxBottomEnd+"─ ")
	b.model, _, _ = strings.Cut(label, grokModelSep)
	return b, true
}

func (b grokBox) typed() string {
	parts := make([]string, len(b.rows))
	for i, r := range b.rows {
		parts[i] = strings.TrimSpace(r)
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func grokAsks(lines []string) bool {
	if _, ok := readGrokApproval(lines); ok {
		return true
	}
	return slices.ContainsFunc(lines, func(l string) bool { return strings.TrimSpace(l) == grokTrustAsk })
}

func grokWorking(lines []string) bool {
	if len(lines) > 0 && slices.Contains(grokFooterHints(lines[len(lines)-1]), grokQueueHint) {
		return true
	}
	return slices.ContainsFunc(lines, func(l string) bool {
		t := strings.TrimSpace(l)
		return strings.HasSuffix(t, grokStop) || strings.HasPrefix(t, grokWaiting) && strings.Contains(t, grokWaitingWords)
	})
}

func grokRule(line string) bool {
	t := strings.TrimRight(strings.TrimSpace(line), "0123456789/─")
	return t == "" && strings.Contains(line, "────────")
}

func readGrokLimitCard(lines []string) (title string, ok bool) {
	if len(lines) == 0 || !slices.Contains(grokFooterHints(lines[len(lines)-1]), grokLimitDismiss) {
		return "", false
	}
	rows := grokCardRows(lines)
	if len(rows) < 2 || rows[0] != "" || !strings.HasSuffix(rows[len(rows)-1], grokLimitSubmit) {
		return "", false
	}
	rows = rows[1 : len(rows)-1]
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	first, options := grokOptionRows(rows)
	if !grokLimitChoices.MatchString(strings.Join(options, "\n")) {
		return "", false
	}
	var words []string
	for _, row := range rows[:first] {
		if row == "" {
			break
		}
		words = append(words, strings.TrimSpace(row))
	}
	title = strings.Join(words, " ")
	return title, grokLimitTitle.MatchString(title)
}

func GrokLimit(screen string) string {
	if GrokNotIdle(screen) != GrokLimitWhy {
		return ""
	}
	title, _ := readGrokLimitCard(cleanLines(screen))
	return title
}

func grokLimitRow(s quitSeen) (quitRow, bool) {
	lines := cleanLines(s.screen)
	if _, r, why := grokAtBox(lines); r == Ready || why != GrokLimitWhy {
		return quitRow{}, false
	}
	rows := s.rows()
	last := func(from int, has string) int {
		for from--; from >= 0 && !strings.Contains(rows[from], has); from-- {
			continue
		}
		return from
	}
	footer := last(len(rows), grokLimitDismiss)
	title := last(max(footer, 0), "Weekly usage")
	if title < 0 {
		return quitRow{}, false
	}
	return quitRow{same: "#{&&:" + sameRow(rows[title], title, false) + "," + sameRow(rows[footer], footer, false) + "}"}, true
}

func grokAtBox(lines []string) (grokBox, NotReady, string) {
	switch {
	case grokAsks(lines):
		return grokBox{}, NotReadyAsking, GrokAsksWhy
	case grokWorking(lines):
		return grokBox{}, NotReadyWorking, GrokWorkingWhy
	}
	if _, ok := readGrokLimitCard(lines); ok {
		return grokBox{}, NotReadyNoInput, GrokLimitWhy
	}
	box, ok := readGrokBox(lines)
	if !ok {
		return grokBox{}, NotReadyNoInput, GrokUnreadWhy
	}
	for _, hint := range grokFooterHints(lines[len(lines)-1]) {
		switch {
		case hint == grokFocusHint:
			return grokBox{}, NotReadyNoInput, GrokUnfocusedWhy
		case !slices.Contains(grokIdleHints, hint) && !strings.HasSuffix(hint, grokNewline):
			return grokBox{}, NotReadyNoInput, GrokUnreadWhy
		}
	}
	if box.top > 0 && grokRule(lines[box.top-1]) {
		return grokBox{}, NotReadyMenu, GrokMenuWhy
	}
	return box, Ready, ""
}

func grokFocusHidden(lines []string) bool {
	last := lines[len(lines)-1]
	return strings.Contains(last, grokDashboard) && !slices.ContainsFunc(grokFooterHints(last), func(h string) bool {
		return h == grokModeHint || h == grokSendHint || strings.HasSuffix(h, grokNewline)
	})
}

func grokAtRest(lines []string) (box grokBox, r NotReady, why string) {
	box, r, why = grokAtBox(lines)
	if r == Ready && box.typed() == grokPlaceholder && grokFocusHidden(lines) {
		return grokBox{}, NotReadyNoInput, GrokUnfocusedWhy
	}
	return box, r, why
}

func GrokReadiness(screen string) (NotReady, string) {
	lines := cleanLines(screen)
	box, r, why := grokAtRest(lines)
	switch {
	case r == NotReadyWorking:
		return r, WorkingWhy + WorkingAdvice
	case r == Ready && box.typed() != "" && grokFocusHidden(lines):
		return NotReadyNoInput, GrokUnreadWhy
	}
	return r, why
}

func GrokNotIdle(screen string) string {
	box, r, why := grokAtRest(cleanLines(screen))
	switch {
	case r == Ready && box.typed() != "":
		return GrokDraftWhy
	case r == NotReadyAsking, r == NotReadyWorking, r == NotReadyMenu, why == GrokUnfocusedWhy, why == GrokLimitWhy:
		return why
	case r != Ready:
		return GrokUnreadWhy
	}
	return ""
}

func GrokIdleAtEmptyBox(screen string) bool { return GrokNotIdle(screen) == "" }

func GrokModel(screen string) string {
	box, _ := readGrokBox(cleanLines(screen))
	return box.model
}

func grokStillAtBox(screen string) bool {
	_, r, _ := grokAtBox(cleanLines(screen))
	return r == Ready
}

func grokStandIn(text string) string {
	n := strings.Count(text, "\n") + 1
	if n < grokStandInLines {
		return ""
	}
	return grokStandInWords + strconv.Itoa(n) + " lines]"
}

func grokPasted(screen, text string) bool {
	box, r, _ := grokAtBox(cleanLines(screen))
	if r != Ready {
		return false
	}
	got := noSpace(box.typed())
	if got == "" {
		return false
	}
	if s := grokStandIn(text); s != "" {
		return got == noSpace(s)
	}
	return got == noSpace(text)
}

func GrokReplyProblem(text string) string {
	cleaned, _ := CleanMessage(text)
	return grokTextProblem(cleaned)
}

func grokTextProblem(text string) string {
	words := strings.Fields(text)
	switch {
	case strings.HasPrefix(strings.TrimSpace(text), "&"):
		return "starts with &, which Grok Build would send to a cloud agent; reply from the agent itself"
	case len(words) > 0 && strings.HasPrefix(words[len(words)-1], "@"):
		return "ends in a word that starts with @, which opens Grok Build's list of files over its box; add a word after it, or send it from its pane"
	}
	return ""
}

func grokQuitReady(screen string) string {
	switch box, r, why := grokAtRest(cleanLines(screen)); {
	case r == NotReadyAsking:
		return HeldByQuestion
	case r == NotReadyWorking:
		return quitWorking
	case r == NotReadyNoInput && why == GrokUnreadWhy:
		return "its input box is not on screen"
	case r != Ready:
		return why
	case box.typed() != "":
		return HeldByDraft
	case !grokSeenIdle(screen, box):
		return GrokNotIdleWhy
	}
	return ""
}

func GrokHoldsBack(screen string) string {
	if why := grokQuitReady(screen); why != "" {
		return why
	}
	if strings.Contains(screen, grokPlanWaits) {
		return HeldByQuestion
	}
	return ""
}

func (d *Desk) grokQuitBlocked(ctx context.Context, name, pane string, pid int) string {
	if why := d.quitPane(ctx, name, pane, pid); why != "" {
		return why
	}
	screen, ok := d.quitScreen(ctx, pane)
	why := grokQuitReady(screen)
	if ok && why == GrokLimitWhy {
		return ""
	}
	if !ok || why == GrokNotIdleWhy {
		return "Arbor can't read Grok Build's screen as idle"
	}
	return why
}

func grokSeenIdle(screen string, box grokBox) bool {
	lines := cleanLines(screen)
	if len(lines) == 0 || box.model == "" || len(box.rows) != 1 || box.bottom >= len(lines) || !strings.Contains(lines[box.bottom], grokModelSep) {
		return false
	}
	hints := grokFooterHints(lines[len(lines)-1])
	if !slices.Contains(hints, grokModeHint) && !slices.Contains(hints, grokArchiveHint) {
		return false
	}
	for _, h := range hints {
		if !slices.Contains(grokEmptyIdleHints, h) {
			return false
		}
	}
	return true
}

func grokBoxEnd(lines []string) int {
	b, ok := readGrokBox(lines)
	if !ok {
		return -1
	}
	return b.bottom - 1
}

func GrokInputText(styled string) (string, bool) {
	b, ok := readGrokBox(cleanLines(ansi.Strip(styled)))
	if !ok {
		return "", false
	}
	return b.typed(), true
}

func GrokAnswer(screen string) string {
	lines := cleanLines(screen)
	b, ok := readGrokBox(lines)
	if !ok {
		return ""
	}
	above := lines[:b.top]
	for len(above) > 0 {
		last := strings.TrimSpace(above[len(above)-1])
		if last != "" && !strings.HasPrefix(last, grokWorkedFor) {
			break
		}
		above = above[:len(above)-1]
	}
	return strings.Join(above, "\n")
}

func GrokLastAnswer(screen string) string {
	lines := cleanLines(screen)
	b, ok := readGrokBox(lines)
	if !ok || b.top == 0 || !strings.HasPrefix(strings.TrimSpace(lines[b.top-1]), grokWorkedFor) {
		return ""
	}
	var out []string
	for _, l := range strings.Split(GrokAnswer(screen), "\n") {
		l = strings.TrimSpace(grokClock.ReplaceAllString(l, ""))
		if strings.HasPrefix(l, grokPrompt+" ") {
			out = nil
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
