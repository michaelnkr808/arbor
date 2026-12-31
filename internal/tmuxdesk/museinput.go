package tmuxdesk

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	musePrompt      = "❯"
	museBusyEnd     = "esc to interrupt)"
	museChoiceHint  = "Use Up/Down"
	museTrustAsk    = "Do you trust this workspace?"
	museBoxRows     = 40
	museAskRows     = 12
	museStandInHead = "[Pasted Content "
	museStandInTail = " chars]"
	MuseAskingWhy   = "It's asking a question; answer it in its pane"
	MuseNoBoxWhy    = "Muse Code is not showing its input box"
	MuseUnreadWhy   = "Arbor can't read Muse Code's screen as idle at its input box; look at it in its pane"
	musePlaceholder = "Type @ to search and insert workspace file paths"
)

var museAskWords = []string{museChoiceHint, "Allow once", "Reject once", "Allow for this session", "Block for this session", "Waiting for approval", "Allow this stage once", "Abort the entire command"}

var museCardHints = []string{museChoiceHint, "Up/Down select", "send a message to skip", "Enter to select", "Enter to confirm", "Enter to edit or submit", "None of the above", "Tell Muse what to do instead"}

var museHeaderRe = regexp.MustCompile(`^Muse Code [0-9]+\.[0-9]+`)

var museAskLabels = []string{"Approve", "Always allow", "Yes, proceed", "Custom answer"}

func museRule(line string) bool {
	return utf8.RuneCountInString(line) >= 8 && strings.HasPrefix(line, "──") && strings.HasSuffix(line, "─")
}

func museBox(lines []string) (rows []string, top int, found bool) {
	n := len(lines)
	if n < 4 || !plainRule(lines[n-2]) || plainRule(lines[n-1]) {
		return nil, 0, false
	}
	for i := n - 3; i >= max(0, n-3-museBoxRows); i-- {
		if !museRule(lines[i]) {
			continue
		}
		rows = lines[i+1 : n-2]
		if len(rows) == 0 || rows[0] != musePrompt && !strings.HasPrefix(rows[0], musePrompt+" ") {
			return nil, 0, false
		}
		return rows, i, true
	}
	return nil, 0, false
}

func museTyped(rows []string) string {
	if len(rows) == 0 {
		return ""
	}
	parts := append([]string{strings.TrimPrefix(rows[0], musePrompt)}, rows[1:]...)
	typed := noSpace(strings.Join(parts, " "))
	if len(rows) == 1 && typed == noSpace(musePlaceholder) {
		return ""
	}
	return typed
}

func museTurnStart(lines []string, end int) int {
	for i := end - 1; i >= 0; i-- {
		t := strings.TrimSpace(lines[i])
		if museHeaderRe.MatchString(t) || strings.HasPrefix(t, musePrompt+" ") {
			return i
		}
	}
	return 0
}

func museWorking(lines []string, top int) bool {
	for _, l := range lines[museTurnStart(lines, top):top] {
		if strings.HasSuffix(strings.TrimSpace(l), museBusyEnd) {
			return true
		}
	}
	return false
}

func museAskRegion(lines []string) []string {
	end := len(lines)
	if _, top, found := museBox(lines); found {
		end = top
	}
	return lines[max(museTurnStart(lines, end), end-museAskRows):end]
}

func museAsks(lines []string) bool {
	for _, l := range museAskRegion(lines) {
		t := strings.TrimSpace(l)
		t = strings.TrimLeft(t, "⟩›> 0123456789.")
		for _, w := range museAskWords {
			if strings.HasPrefix(t, w) {
				return true
			}
		}
		for _, w := range museAskLabels {
			if t == w {
				return true
			}
		}
		if t == museTrustAsk {
			return true
		}
	}
	return false
}

func museFooter(lines []string) bool {
	return len(lines) > 0 && museModel(lines[len(lines)-1]) != ""
}

type MuseState int

const (
	MuseUnknown MuseState = iota
	MuseIdle
	MuseWorking
	MuseAsking
)

func MuseScreen(screen string) (state MuseState, model string) {
	lines := cleanLines(screen)
	rows, top, found := museBox(lines)
	if found {
		model = museModel(lines[len(lines)-1])
	}
	switch {
	case museAsks(lines):
		return MuseAsking, model
	case !found:
		return MuseUnknown, ""
	case museWorking(lines, top):
		return MuseWorking, model
	case len(rows) == 1 && museTyped(rows) == "" && museFooter(lines):
		return MuseIdle, model
	}
	return MuseUnknown, model
}

func MuseQuestion(screen string) string {
	for _, l := range museAskRegion(cleanLines(screen)) {
		if strings.TrimSpace(l) == museTrustAsk {
			return museTrustAsk
		}
	}
	return ""
}

func museModel(status string) string {
	parts := strings.Split(strings.TrimSpace(status), " · ")
	if len(parts) < 3 {
		return ""
	}
	return strings.TrimSpace(parts[0])
}

func MuseReadiness(screen string) (NotReady, string) {
	lines := cleanLines(screen)
	_, top, found := museBox(lines)
	switch {
	case museAsks(lines):
		return NotReadyAsking, MuseAskingWhy
	case !found:
		return NotReadyNoInput, MuseNoBoxWhy
	case museWorking(lines, top):
		return NotReadyWorking, WorkingWhy + WorkingAdvice
	case !museFooter(lines):
		return NotReadyMenu, MuseUnreadWhy
	}
	return Ready, ""
}

func MuseNotIdle(screen string) string {
	switch why := museQuitReady(screen); why {
	case "":
		return ""
	case "something is already typed in its input box":
		return "a message is being written in its box"
	default:
		return why
	}
}

func museAtBox(screen string) bool {
	r, _ := MuseReadiness(screen)
	return r == Ready
}

func MuseInputText(screen string) (typed string, found bool) {
	rows, _, ok := museBox(cleanLines(screen))
	if !ok {
		return "", false
	}
	return museTyped(rows), true
}

func museTypedOverList(screen string) (typed string, found bool) {
	rows, _, ok := museBox(cleanLines(screen))
	if !ok {
		return "", false
	}
	return museTyped(museOverList(rows)), true
}

func museOverList(rows []string) []string {
	first := strings.TrimSpace(strings.TrimPrefix(rows[0], musePrompt))
	if strings.HasPrefix(first, "/") && !strings.Contains(first, " ") && len(rows) > 1 && strings.HasPrefix(strings.TrimSpace(rows[1]), "/") {
		return rows[:1]
	}
	return rows
}

func museBoxEnd(lines []string) int {
	rows, top, ok := museBox(lines)
	if !ok {
		return -1
	}
	return top + len(museOverList(rows))
}

func musePasted(screen, text string) bool {
	if !museAtBox(screen) {
		return false
	}
	rows, _, _ := museBox(cleanLines(screen))
	got := museTyped(rows)
	if got == "" {
		return false
	}
	if got == noSpace(text) {
		return true
	}
	if len(rows) != 1 {
		return false
	}
	n, ok := strings.CutPrefix(strings.TrimSpace(strings.TrimPrefix(rows[0], musePrompt)), museStandInHead)
	if n, ok = strings.CutSuffix(n, museStandInTail); !ok {
		return false
	}
	count, err := strconv.Atoi(n)
	return err == nil && count == utf8.RuneCountInString(text)
}

func museQuitReady(screen string) string {
	switch r, _ := MuseReadiness(screen); r {
	case Ready:
	case NotReadyAsking:
		return HeldByQuestion
	case NotReadyWorking:
		return "it is working"
	case NotReadyMenu:
		return "Arbor can't read its screen as idle at its input box"
	default:
		return "its input box is not on screen"
	}
	if typed, _ := MuseInputText(screen); typed != "" {
		return HeldByDraft
	}
	return ""
}

func MuseHoldsBack(screen string) string {
	if why := museQuitReady(screen); why != "" {
		return why
	}
	lines := cleanLines(screen)
	_, top, _ := museBox(lines)
	for _, l := range lines[museTurnStart(lines, top):top] {
		for _, hint := range museCardHints {
			if strings.Contains(l, hint) {
				return HeldByQuestion
			}
		}
	}
	return ""
}

func museQuitPicked(screen, typed, shows string) bool {
	lines := cleanLines(screen)
	rows, top, found := museBox(lines)
	if !found || museWorking(lines, top) || museAsks(lines) || len(rows) != 2 {
		return false
	}
	if strings.TrimSpace(strings.TrimPrefix(rows[0], musePrompt)) != typed {
		return false
	}
	rest, ok := strings.CutPrefix(strings.TrimSpace(rows[1]), typed+" ")
	return ok && strings.TrimSpace(rest) == shows
}

func MuseAnswer(screen string) string {
	lines := cleanLines(screen)
	_, top, found := museBox(lines)
	if !found {
		return ""
	}
	from := museLastMessage(lines[:top])
	if from < 0 {
		return ""
	}
	return museSaid(lines[from+1 : top])
}

func museLastMessage(above []string) int {
	for i := len(above) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(above[i]); t == musePrompt || strings.HasPrefix(t, musePrompt+" ") {
			return i
		}
	}
	return -1
}

func museSaid(lines []string) string {
	var out []string
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), museRecapMark) {
			break
		}
		if strings.HasPrefix(strings.TrimSpace(l), museDoneMark) {
			continue
		}
		out = append(out, strings.TrimPrefix(strings.TrimPrefix(l, museAnswerMark), "  "))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

const (
	museAnswerMark = "◆ "
	museDoneMark   = "◆ Worked for "
	museRecapMark  = "◆ Recap:"
)

var museResumeNote = regexp.MustCompile(`(?m)^(session [0-9a-f]{8}-[0-9a-f-]+ |warning: the previous run of this session )`)

var museBanner = regexp.MustCompile(`^\s*Muse Code \d+\.\d+`)

func MuseLastAnswer(screen string) string {
	lines := cleanLines(screen)
	_, top, found := museBox(lines)
	if !found {
		return ""
	}
	since := lines[museLastMessage(lines[:top])+1 : top]
	if slices.ContainsFunc(since, museBanner.MatchString) {
		return ""
	}
	answer := museSaid(since)
	if at := museResumeNote.FindStringIndex(answer); at != nil {
		answer = answer[:at[0]]
	}
	return strings.TrimSpace(answer)
}
