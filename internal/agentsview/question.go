package agentsview

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const WaitsInPane = "waiting for your answer in its pane"

var screenQuestions = map[string]func(string) tmuxdesk.Question{
	programs.IDClaudeCode:  claudeQuestion,
	programs.IDCodex:       tmuxdesk.CodexQuestion,
	programs.IDOpenCode:    openCodeQuestion,
	programs.IDAntigravity: antigravityQuestion,
	programs.IDGrok:        tmuxdesk.GrokAsked,
	programs.IDMuse:        tmuxdesk.MuseAsked,
}

var askedWords = map[string]func(about string) string{programs.IDOpenCode: openCodeAsked}

const (
	claudeTabsRow  = "←"
	claudeTabsEnd  = "→"
	claudeRuleRow  = "──"
	claudeAmendRow = "Tab to amend"
	claudePlanAsk  = "Would you like to proceed?"
	claudePlanEdit = "ctrl+g to edit"
	asksTime       = 2 * time.Second
)

var claudeTabMarks = strings.NewReplacer("☐", "", "☒", "")

func claudeAsked(about string) string {
	head, rest, _ := strings.Cut(about, "\n")
	bare := claudeTabMarks.Replace(head)
	switch {
	case strings.HasPrefix(head, claudeTabsRow):
		return bare
	case bare != head:
		return bare + "\n" + rest
	}
	return about
}

func claudeAskOf(screen string) string {
	k := programs.ByID(programs.IDClaudeCode)
	if q := ScreenQuestion(k.Program, screen); q.Read() {
		return claudeAsked(q.About)
	}
	rows := nonBlankTail(screen, previewLines)
	picks, edits := false, false
	for i := len(rows) - 1; i > 0; i-- {
		row := rows[i]
		switch {
		case strings.HasSuffix(row, claudeAmendRow), strings.HasPrefix(row, claudeTabsRow) && screenShortened.MatchString(row):
			return ""
		case picks && strings.HasPrefix(row, claudeTabsRow) && strings.HasSuffix(row, claudeTabsEnd) && strings.HasPrefix(rows[i-1], claudeRuleRow):
			return claudeAsked(row)
		case edits && row == claudePlanAsk:
			return row
		}
		picks = picks || strings.HasPrefix(row, "Enter to select") || strings.HasSuffix(row, ". Cancel")
		edits = edits || strings.HasPrefix(row, claudePlanEdit)
	}
	return ""
}

type askRead struct{ size, about string }

func readAsks(ctx context.Context, desk *tmuxdesk.Desk, sessions []claudecode.Session, tmux tmuxResult, ownPane string) map[string]askRead {
	if desk == nil || !desk.Available() {
		return nil
	}
	began, reads := time.Now(), map[string]askRead{}
	for _, s := range sessions {
		pane := tmux.Panes[s.ID]
		if s.State != claudecode.StateNeedsYou || pane == "" || pane == ownPane || time.Since(began) >= asksTime {
			continue
		}
		if text, err := desk.CapturePaneByID(ctx, pane, previewLines); err == nil {
			reads[s.ID] = askRead{size: pane + " " + tmux.Sizes[s.ID], about: claudeAskOf(text)}
		}
	}
	return reads
}

func questionAsked(p CodexPane) string {
	if words := askedWords[programs.ByRuntime(p.Runtime).ID]; words != nil {
		return words(p.Question.About)
	}
	return p.Question.About
}

func claudeQuestion(screen string) tmuxdesk.Question {
	return tmuxdesk.PromptQuestion(programs.ByID(programs.IDClaudeCode).Program, screen)
}

func ScreenQuestion(program, screen string) tmuxdesk.Question {
	read := screenQuestions[programs.ByProgram(program).ID]
	if read == nil {
		return tmuxdesk.Question{}
	}
	q := read(screen)
	if screenShortened.MatchString(q.About) || screenShortened.MatchString(q.Choices) {
		return tmuxdesk.Question{}
	}
	return tmuxdesk.Question{About: ui.SafeText(q.About), Choices: ui.SafeText(q.Choices)}
}

func (m *State) LookAt(key string) { m.agents.lookAt = key }

func (m *State) previewRow() (Row, bool) {
	if m.agents.lookAt == "" {
		return m.CursorRow()
	}
	for _, r := range m.agentRowsWith(false) {
		if r.Key == m.agents.lookAt {
			return r, true
		}
	}
	return Row{}, false
}

func (m *State) questionOf(row Row) tmuxdesk.Question {
	if row.TmuxName == "" || row.Remote != nil {
		return tmuxdesk.Question{}
	}
	for _, p := range slices.Concat(m.agents.CodexPanes, m.agents.OpenCodePanes, m.agents.BasicPanes) {
		if p.Name == row.TmuxName && programs.ByRuntime(p.Runtime).ID == programs.ByRuntime(row.Runtime).ID && p.State == CodexNeedsYou && p.Question.Read() {
			return p.Question
		}
	}
	pre := m.agents.Preview
	if pre.Name != row.TmuxName || pre.Pane == "" || !pre.Question.Read() {
		return tmuxdesk.Question{}
	}
	if t, why := m.answerTargetFor(row); why != "" || t.Pane.PaneID != pre.Pane {
		return tmuxdesk.Question{}
	}
	return pre.Question
}

func (m *State) AskOf(row Row) (words string, q tmuxdesk.Question) {
	switch s := row.Session; {
	case !row.NeedsYou() || row.Worker || row.Remote != nil:
		return "", q
	case s != nil && s.State != claudecode.StateNeedsYou:
		return "", q
	case s != nil && row.TmuxName == "":
		return s.Reason, q
	}
	if q = m.questionOf(row); q.Read() {
		return q.About, q
	}
	switch {
	case row.Session != nil && !claudecode.OnlyWaits(row.Session.Reason):
		return row.Session.Reason, q
	case row.Asks != "" && screenAsks[programs.ByRuntime(row.Runtime).ID] == nil:
		return row.Asks, q
	}
	if limit := m.LimitWords(row); limit != "" {
		return limit, q
	}
	return WaitsInPane, q
}

var (
	screenShortened = regexp.MustCompile(`(?im)…|(^|[^/])\.\.\.$|\b\d+\s+(more|lines?|rows?|hidden)\b`)
	screenChoice    = regexp.MustCompile(`^(\d+)\.\s+(\S.*)$`)
	openCodeAside   = regexp.MustCompile(`\S {4,}\S`)
	openCodeOptions = []string{openCodeAllowOnce, openCodeAlwaysAllow, openCodeRejectOption}
)

func splitChoices(rows []string) (above, choices []string, sure bool) {
	first := -1
	for i, r := range rows {
		if m := screenChoice.FindStringSubmatch(r); m != nil && m[1] == "1" {
			if first >= 0 {
				return nil, nil, false
			}
			first = i
		}
	}
	if first < 0 {
		return rows, nil, true
	}
	for _, r := range rows[first:] {
		if m := screenChoice.FindStringSubmatch(r); m != nil && m[1] == strconv.Itoa(len(choices)+1) {
			choices = append(choices, r)
		} else if r != "" {
			choices[len(choices)-1] += " " + r
		}
	}
	return rows[:first], choices, true
}

const (
	openCodeBoxMost   = 15
	openCodeNarrow    = 80
	openCodeRightPad  = 3
	openCodeUnderBody = 2
)

func openCodeQuestion(screen string) tmuxdesk.Question {
	if state, _ := OpenCodeScreen(screen); state != CodexNeedsYou {
		return tmuxdesk.Question{}
	}
	if !openCodeAsking(nonBlankTail(screen, codexTailLines)) {
		return tmuxdesk.NewQuestion([]string{openCodeOfferTitle, openCodeOfferText}, []string{openCodeOfferKeep, openCodeOfferDismiss, openCodeOfferSubscribe})
	}
	rows := strings.Split(strings.ReplaceAll(screen, "\r", ""), "\n")
	bordered := func(i int) bool { return strings.HasPrefix(strings.TrimSpace(rows[i]), openCodeBoxBorder) }
	end := len(rows)
	for end > 0 && !bordered(end-1) {
		end--
	}
	last := end - 1
	for last > 0 && strings.Trim(rows[last], " "+openCodeBoxBorder) == "" {
		last--
	}
	top := last
	for top > 0 && bordered(top-1) {
		top--
	}
	keys, _ := openCodeKeyRow(rows[last])
	switch {
	case openCodeRejectRow(keys):
		return tmuxdesk.NewQuestion([]string{openCodeReject, openCodeRejectHint}, nil)
	case openCodeFormRow(keys):
		return openCodeForm(rows[top:last], keys, top)
	}
	return openCodeAsks(rows, top, last, end)
}

const openCodeFormAsked = "an OpenCode form"

func openCodeAsked(about string) string {
	switch {
	case about == "", strings.HasPrefix(about, openCodeReject):
		return ""
	case strings.HasPrefix(about, openCodePermission), strings.HasPrefix(about, openCodeOfferTitle):
		return about
	}
	return openCodeFormAsked
}

func openCodeForm(box, keys []string, top int) tmuxdesk.Question {
	if top < 1 || slices.Contains(keys, openCodeFormScroll) {
		return tmuxdesk.Question{}
	}
	inside := make([]string, len(box))
	for i, row := range box {
		_, in, _ := strings.Cut(row, openCodeBoxBorder)
		inside[i] = strings.TrimSpace(in)
		if openCodeAside.MatchString(inside[i]) {
			return tmuxdesk.Question{}
		}
	}
	above, choices, sure := splitChoices(inside)
	if !sure {
		return tmuxdesk.Question{}
	}
	return tmuxdesk.NewQuestion(above, choices)
}

func openCodeAsks(rows []string, top, last, end int) tmuxdesk.Question {
	keys, _ := openCodeKeyRow(rows[last])
	options, edge := last, 0
	if firstOf(keys) == openCodeAllowOnce {
		before, _, _ := strings.Cut(rows[last], openCodeConfirm)
		edge = ansi.StringWidth(before + openCodeConfirm)
	} else {
		for options--; options > top; options-- {
			if parts, ok := openCodeKeyRow(rows[options]); ok {
				keys = append(parts, keys...)
				break
			}
		}
	}
	if firstOf(keys) != openCodeAllowOnce {
		return tmuxdesk.Question{}
	}
	var inside []string
	title := -1
	for i := top; i < options; i++ {
		row := rows[i]
		switch {
		case edge == 0 && ansi.StringWidth(strings.TrimRight(row, " ")) >= openCodeNarrow:
			return tmuxdesk.Question{}
		case edge > 0:
			if strings.TrimSpace(ansi.Cut(row, edge, edge+openCodeRightPad)) != "" {
				return tmuxdesk.Question{}
			}
			row = ansi.Truncate(row, edge, "")
		}
		_, in, _ := strings.Cut(row, openCodeBoxBorder)
		in = strings.TrimSpace(in)
		if strings.HasSuffix(in, openCodePermission) && len([]rune(in)) <= len([]rune(openCodePermission))+2 {
			if title >= 0 {
				return tmuxdesk.Question{}
			}
			title = len(inside)
		}
		inside = append(inside, in)
	}
	if title < 0 {
		return tmuxdesk.Question{}
	}
	body, under := inside[title+1:], 0
	for under < len(body) && body[len(body)-1-under] == "" {
		under++
	}
	full := slices.ContainsFunc(keys, func(k string) bool { return strings.HasSuffix(k, " "+openCodeMinimize) })
	boxTop := top + title - 1
	switch {
	case under == len(body), under < openCodeUnderBody:
		return tmuxdesk.Question{}
	case full && under == openCodeUnderBody:
		return tmuxdesk.Question{}
	case !full && (boxTop < 1 || end-boxTop >= openCodeBoxMost):
		return tmuxdesk.Question{}
	}
	var choices []string
	for _, k := range keys {
		if slices.Contains(openCodeOptions, k) {
			choices = append(choices, k)
		}
	}
	return tmuxdesk.NewQuestion(append([]string{openCodePermission}, body...), choices)
}

func antigravityQuestion(screen string) tmuxdesk.Question {
	if AntigravityAsks(screen) == "" {
		return tmuxdesk.Question{}
	}
	lines := nonBlankTail(screen, previewLines)
	end := len(lines) - 2
	asks := end - 1
	for asks > 0 && !strings.HasSuffix(lines[asks], "?") {
		asks--
	}
	about := []string{lines[asks]}
	under, head := lines[asks+1:end], antigravityCommandHead
	if strings.HasPrefix(lines[asks], antigravityTrustHead) {
		head = antigravityFolderHead
	}
	at := asks - 1
	for at >= 0 && lines[at] != head {
		if strings.Trim(lines[at], "─") == "" {
			return tmuxdesk.Question{}
		}
		at--
	}
	if at < 0 || at == asks-1 {
		return tmuxdesk.Question{}
	}
	about = append(about, lines[at+1:asks]...)
	rows := make([]string, len(under))
	for i, l := range under {
		rows[i] = strings.TrimSpace(strings.TrimPrefix(l, antigravitySelected))
	}
	above, choices, sure := splitChoices(rows)
	if !sure {
		return tmuxdesk.Question{}
	}
	if len(choices) > 0 {
		return tmuxdesk.NewQuestion(append(about, above...), choices)
	}
	first := slices.IndexFunc(under, func(l string) bool { return strings.HasPrefix(l, antigravitySelected) })
	if first > 0 && strings.HasPrefix(under[first-1], "Yes, ") {
		first--
	}
	if first < 0 {
		return tmuxdesk.Question{}
	}
	return tmuxdesk.NewQuestion(append(about, rows[:first]...), rows[first:])
}
