package tmuxdesk

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	openCodeBoxBorder   = "┃"
	openCodeRuleCorner  = "╹"
	openCodeRuleFill    = "▀"
	openCodeMetaDot     = " · "
	openCodePlaceholder = "Ask anything… \""
	openCodeStandInOver = 150
	openCodeMinWidth    = 44
	openCodeTextIndent  = 3
	openCodeFolderMarks = "/~…"
	openCodeInterrupt   = "esc interrupt"
	openCodeInterrupt2  = "esc again to interrupt"
	openCodeSpinnerRune = "■⬝"
	openCodeSpinnerOff  = "[⋯]"
	openCodeEsc         = "esc "
	openCodeCursorMark  = "arbor-cursor"
	OpenCodeAskingWhy   = "It's asking you something; answer it in its pane"
	openCodeNoBox       = "OpenCode is not showing its input box"
	openCodeNotIdleBox  = "OpenCode is not idle at its input box"
	openCodeUnreadBox   = "OpenCode is not showing its input box as Arbor reads it"
	OpenCodeTooNarrow   = "narrower than 44 columns"
	openCodeNarrow      = "its pane is " + OpenCodeTooNarrow
	openCodeHalfKey     = "it is waiting for the rest of a key"
	openCodeOver        = "a list or dialog is open over its input box"
	openCodeUnread      = "Arbor could not read where its cursor is"
	openCodeHint        = "Arbor can't tell its hint from typed text"
	openCodeNotAtTop    = "its cursor is not at the start of its input box"
	openCodeTyped       = "something is already typed in its input box"
	openCodeLogoRunes   = "█▀▄ "
)

var openCodeExitWords = []string{"exit", "quit", ":q"}

var openCodeAttachKinds = []string{".avif", ".gif", ".jpeg", ".jpg", ".m4v", ".mov", ".mp4", ".pdf", ".png", ".svg", ".webp"}

var openCodeAskingMarks = []string{"Permission required", "Reject permission", "esc dismiss", "esc close"}

type openCodeCell struct {
	r      rune
	fg, bg string
}

type openCodeColours struct{ fg, bg string }

func (c *openCodeColours) apply(params string) {
	if params == "" {
		params = "0"
	}
	ps := strings.Split(params, ";")
	for k := 0; k < len(ps); k++ {
		p := ps[k]
		switch {
		case strings.HasPrefix(p, "38:"):
			c.fg = p
		case strings.HasPrefix(p, "48:"):
			c.bg = p
		case strings.Contains(p, ":"):
		case p == "0" || p == "":
			c.fg, c.bg = "", ""
		case p == "39":
			c.fg = ""
		case p == "49":
			c.bg = ""
		case p == "38" || p == "48" || p == "58":
			n := 0
			if k+1 < len(ps) {
				switch ps[k+1] {
				case "5":
					n = 2
				case "2":
					n = 4
				}
			}
			end := min(len(ps), k+1+n)
			colour := strings.Join(ps[k+1:end], ";")
			if p == "38" {
				c.fg = colour
			} else if p == "48" {
				c.bg = colour
			}
			k = end - 1
		default:
			if v, err := strconv.Atoi(p); err == nil {
				switch {
				case v >= 30 && v <= 37 || v >= 90 && v <= 97:
					c.fg = p
				case v >= 40 && v <= 47 || v >= 100 && v <= 107:
					c.bg = p
				}
			}
		}
	}
}

func openCodeCells(styled string) [][]openCodeCell {
	var c openCodeColours
	var rows [][]openCodeCell
	for _, line := range strings.Split(styled, "\n") {
		var row []openCodeCell
		rs := []rune(line)
		for i := 0; i < len(rs); i++ {
			r := rs[i]
			if r == 0x1b {
				if i+1 < len(rs) && rs[i+1] == '[' {
					j := i + 2
					for j < len(rs) && (rs[j] < 0x40 || rs[j] > 0x7e) {
						j++
					}
					if j < len(rs) && rs[j] == 'm' {
						c.apply(string(rs[i+2 : j]))
					}
					i = j
					continue
				}
				for i+1 < len(rs) && rs[i+1] != 0x07 && rs[i+1] != '\\' {
					i++
				}
				i++
				continue
			}
			if r == '\t' || r == 0xa0 {
				r = ' '
			}
			if unicode.IsControl(r) {
				continue
			}
			row = append(row, openCodeCell{r: r, fg: c.fg, bg: c.bg})
		}
		rows = append(rows, row)
	}
	return rows
}

func openCodePlainRows(screen string) []string {
	rows := strings.Split(strings.TrimSuffix(screen, "\n"), "\n")
	for i, row := range rows {
		rows[i] = strings.TrimRight(strings.Map(func(r rune) rune {
			if r == '\t' || r == 0xa0 {
				return ' '
			}
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, row), " ")
	}
	return rows
}

type openCodeBox struct {
	col    int
	width  int
	top    int
	text   []string
	meta   int
	status string
}

func openCodeRuleRow(row string) int {
	rest, ok := strings.CutPrefix(strings.TrimSpace(row), openCodeRuleCorner)
	fill := strings.TrimLeft(rest, openCodeRuleFill)
	n := utf8.RuneCountInString(rest) - utf8.RuneCountInString(fill)
	if !ok || n == 0 || fill != "" && (!strings.HasPrefix(fill, "  ") || strings.Contains(fill, openCodeRuleFill)) {
		return 0
	}
	return n
}

func openCodeIndent(row string) int {
	return utf8.RuneCountInString(row) - utf8.RuneCountInString(strings.TrimLeft(row, " "))
}

func openCodeBordered(row string, col, width int) (string, bool) {
	rs := []rune(row)
	if len(rs) <= col || strings.TrimSpace(string(rs[:col])) != "" || string(rs[col]) != openCodeBoxBorder {
		return "", false
	}
	return strings.TrimRight(string(rs[col+1:min(len(rs), col+1+width)]), " "), true
}

func openCodeLastRule(rows []string) (at, width int) {
	for i := len(rows) - 1; i >= 0; i-- {
		if n := openCodeRuleRow(rows[i]); n > 0 {
			return i, n
		}
	}
	return -1, 0
}

func openCodeFindBox(rows []string) (openCodeBox, bool) {
	rule, width := openCodeLastRule(rows)
	if rule < 4 || rule+1 >= len(rows) {
		return openCodeBox{}, false
	}
	col := openCodeIndent(rows[rule])
	status := rows[rule+1]
	if strings.TrimSpace(status) == "" || openCodeIndent(status) != col {
		return openCodeBox{}, false
	}
	if meta, ok := openCodeBordered(rows[rule-1], col, width); !ok || strings.TrimSpace(meta) == "" {
		return openCodeBox{}, false
	}
	if pad, ok := openCodeBordered(rows[rule-2], col, width); !ok || pad != "" {
		return openCodeBox{}, false
	}
	top := rule - 2
	for top > 0 {
		if _, ok := openCodeBordered(rows[top-1], col, width); !ok {
			break
		}
		top--
	}
	if pad, _ := openCodeBordered(rows[top], col, width); pad != "" || top+1 > rule-3 {
		return openCodeBox{}, false
	}
	box := openCodeBox{col: col, width: width, top: top + 1, meta: rule - 1, status: strings.TrimSpace(status)}
	for i := top + 1; i <= rule-3; i++ {
		t, _ := openCodeBordered(rows[i], col, width)
		box.text = append(box.text, strings.TrimSpace(t))
	}
	return box, true
}

func openCodeHoldsText(rows []string) bool {
	box, ok := openCodeBoxUnderList(rows)
	return ok && !openCodeBoxEmpty(box)
}

func openCodeBoxUnderList(rows []string) (openCodeBox, bool) {
	rule, width := openCodeLastRule(rows)
	if rule < 4 || rule+1 >= len(rows) {
		return openCodeBox{}, false
	}
	box := openCodeBox{col: openCodeIndent(rows[rule]), width: width, meta: rule - 1}
	if meta, ok := openCodeBordered(rows[rule-1], box.col, width); !ok || !strings.Contains(meta, openCodeMetaDot) {
		return openCodeBox{}, false
	}
	if pad, ok := openCodeBordered(rows[rule-2], box.col, width); !ok || pad != "" {
		return openCodeBox{}, false
	}
	for i := rule - 3; i > 0; i-- {
		text, ok := openCodeBordered(rows[i], box.col, width)
		if !ok {
			return openCodeBox{}, false
		}
		if strings.TrimSpace(text) == "" {
			box.top = i + 1
			return box, len(box.text) > 0
		}
		box.text = append([]string{strings.TrimSpace(text)}, box.text...)
	}
	return openCodeBox{}, false
}

func (b openCodeBox) typed() string { return strings.TrimSpace(strings.Join(b.text, " ")) }

func openCodeSpinner(word string) bool {
	return word == openCodeSpinnerOff || word != "" && strings.Trim(word, openCodeSpinnerRune) == ""
}

func openCodeWorking(rows []string) bool {
	for _, row := range rows {
		words := strings.Fields(row)
		for i := 1; i < len(words); i++ {
			rest := strings.Join(words[i:], " ")
			if openCodeSpinner(words[i-1]) && (strings.HasPrefix(rest, openCodeInterrupt) || strings.HasPrefix(rest, openCodeInterrupt2)) {
				return true
			}
		}
	}
	return false
}

func openCodeLastRows(rows []string, n int) []string {
	var out []string
	for i := len(rows) - 1; i >= 0 && len(out) < n; i-- {
		if strings.TrimSpace(rows[i]) != "" {
			out = append([]string{rows[i]}, out...)
		}
	}
	return out
}

func openCodeAsks(rows []string) bool {
	for _, row := range openCodeLastRows(rows, 18) {
		for _, mark := range openCodeAskingMarks {
			if strings.Contains(row, mark) {
				return true
			}
		}
	}
	return false
}

func openCodeStatusIdle(status string) bool {
	parts := openCodeGap(status)
	if len(parts) < 2 || !strings.ContainsRune(openCodeFolderMarks, []rune(parts[0])[0]) {
		return false
	}
	for _, part := range parts[1:] {
		if strings.HasPrefix(part, openCodeEsc) {
			return false
		}
	}
	return true
}

func openCodeGap(row string) []string {
	var parts []string
	for _, part := range strings.Split(strings.TrimSpace(row), "  ") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

func openCodeAtBox(rows []string) (openCodeBox, NotReady, string) {
	if openCodeWorking(openCodeLastRows(rows, 2)) {
		return openCodeBox{}, NotReadyWorking, WorkingWhy + WorkingAdvice
	}
	box, ok := openCodeFindBox(rows)
	switch {
	case !ok && openCodeAsks(rows):
		return box, NotReadyAsking, OpenCodeAskingWhy
	case !ok && openCodeHoldsText(rows):
		return box, NotReadyNoInput, BoxHeldWhy
	case !ok && openCodeCovered(rows):
		return box, NotReadyNoInput, OpenCodeDialogWhy
	case !ok:
		return box, NotReadyNoInput, openCodeNoBox
	case strings.HasSuffix(box.status, openCodeShellKeys):
		return box, NotReadyNoInput, OpenCodeShellWhy
	}
	meta, _ := openCodeBordered(rows[box.meta], box.col, box.width)
	idle, dot := openCodeStatusIdle(box.status), strings.Contains(meta, openCodeMetaDot)
	switch {
	case idle && dot:
		return box, Ready, ""
	case openCodeDrawnWidth(rows, box) < openCodeMinWidth:
		return box, NotReadyNoInput, OpenCodeNarrowWhy
	case !idle:
		return box, NotReadyNoInput, openCodeNotIdleBox
	}
	return box, NotReadyNoInput, openCodeUnreadBox
}

func openCodeDrawnWidth(rows []string, box openCodeBox) int {
	width := 2*box.col + 1 + box.width
	for _, row := range rows {
		width = max(width, utf8.RuneCountInString(row))
	}
	return width
}

func openCodeCovered(rows []string) bool {
	return slices.ContainsFunc(rows, func(row string) bool {
		parts := openCodeGap(row)
		return len(parts) == 2 && parts[1] == strings.TrimSpace(openCodeEsc)
	})
}

func OpenCodeInputText(styled string) (typed string, found bool) {
	l := readOpenCodeLook(styled)
	box, ok := openCodeFindBox(l.rows)
	if !ok {
		return "", false
	}
	return l.typed(box)
}

func OpenCodeUntoldWhy(styled string) string {
	l := readOpenCodeLook(styled)
	box, ok := openCodeFindBox(l.rows)
	if !ok {
		return ""
	}
	return openCodeHintWords(l.hintWhy(box))
}

type NotAtBoxError struct{ Why string }

func (e NotAtBoxError) Error() string { return e.Why }
func (e NotAtBoxError) Unwrap() error { return ErrScreenChanged }

func openCodeHintWords(why string) string {
	switch why {
	case openCodeHalfKey:
		return OpenCodeHalfKeyWhy
	case openCodeHint:
		return OpenCodeHintWhy
	}
	return ""
}

func (l openCodeLook) inTheWay() string {
	why := openCodeQuitReady(l)
	if said := openCodeHintWords(why); said != "" {
		return said
	}
	switch _, r, plain := openCodeAtBox(l.rows); {
	case why == "" || r == NotReadyAsking:
	case r == NotReadyWorking:
		return OpenCodeWorkingWhy
	case l.read && l.width < openCodeMinWidth:
		return OpenCodeNarrowWhy
	case plain == BoxHeldWhy:
		return OpenCodeDraftWhy
	case plain == OpenCodeShellWhy || plain == OpenCodeDialogWhy:
		return plain
	}
	return openCodeStopWords(why)
}

func (l openCodeLook) stopBlocked() string {
	if why := openCodeQuitReady(l); openCodeHintWords(why) != "" {
		return openCodeStopWords(why)
	}
	return l.inTheWay()
}

func openCodeRefusal(l openCodeLook) error {
	if why := l.inTheWay(); why != "" {
		return NotAtBoxError{why}
	}
	return ErrScreenChanged
}

func OpenCodeAnswer(screen string) string {
	rows := openCodePlainRows(screen)
	box, ok := openCodeFindBox(rows)
	if !ok || box.top < 1 {
		return ""
	}
	above := openCodeTrimEnd(rows[:box.top-1])
	if n := len(above); n > 0 && strings.Count(above[n-1], openCodeMetaDot) >= 2 {
		above = openCodeTrimEnd(above[:n-1])
	}
	return strings.Join(above, "\n")
}

func openCodeTrimEnd(rows []string) []string {
	for len(rows) > 0 && strings.TrimSpace(rows[len(rows)-1]) == "" {
		rows = rows[:len(rows)-1]
	}
	return rows
}

func OpenCodeReadiness(screen string) (NotReady, string) {
	_, r, why := openCodeAtBox(openCodePlainRows(screen))
	return r, why
}

type openCodeLook struct {
	styled        string
	rows          []string
	cells         [][]openCodeCell
	cursor        bool
	x, y          int
	width, height int
	read          bool
}

func openCodeCursorFormat() string {
	return openCodeCursorMark + " #{cursor_flag} #{cursor_x} #{cursor_y} #{pane_width} #{pane_height}"
}

func readOpenCodeLook(out string) openCodeLook {
	out = strings.TrimSuffix(out, "\n")
	at := strings.LastIndex(out, "\n")
	last := out[at+1:]
	var l openCodeLook
	f := strings.Fields(last)
	if len(f) == 6 && f[0] == openCodeCursorMark {
		n := make([]int, 5)
		ok := true
		for i := range n {
			v, err := strconv.Atoi(f[i+1])
			ok = ok && err == nil
			n[i] = v
		}
		if ok && at >= 0 {
			l.cursor, l.x, l.y, l.width, l.height, l.read = n[0] == 1, n[1], n[2], n[3], n[4], true
			out = out[:at]
		}
	}
	l.styled = out
	l.cells = openCodeCells(out)
	l.rows = make([]string, len(l.cells))
	for i, row := range l.cells {
		var b strings.Builder
		for _, c := range row {
			b.WriteRune(c.r)
		}
		l.rows[i] = strings.TrimRight(b.String(), " ")
	}
	return l
}

func (l openCodeLook) plain() string { return strings.Join(l.rows, "\n") }

func (l openCodeLook) cursorRow() int { return len(l.rows) - l.height + l.y }

func openCodeFind(row []openCodeCell, from int, text string) int {
	want := []rune(text)
	for i := from; i+len(want) <= len(row); i++ {
		match := true
		for j, r := range want {
			if row[i+j].r != r {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func (l openCodeLook) metaColours(box openCodeBox) (muted, base string, ok bool) {
	if box.meta >= len(l.cells) {
		return "", "", false
	}
	row := l.cells[box.meta]
	at := openCodeFind(row, box.col+1, openCodeMetaDot)
	model := at + utf8.RuneCountInString(openCodeMetaDot)
	if at < 0 || model >= len(row) || row[model].r == ' ' {
		return "", "", false
	}
	return row[at+1].fg, row[model].fg, true
}

func (l openCodeLook) hintWhy(box openCodeBox) string {
	switch muted, base, ok := l.metaColours(box); {
	case !ok || muted == base && base == "":
		return openCodeHint
	case muted == base:
		return openCodeHalfKey
	}
	return ""
}

func (l openCodeLook) atBox() (openCodeBox, NotReady, string) {
	box, r, why := openCodeAtBox(l.rows)
	if r != Ready {
		return box, r, why
	}
	switch hint := l.hintWhy(box); {
	case !l.read:
		return box, NotReadyNoInput, openCodeUnread
	case l.width < openCodeMinWidth:
		return box, NotReadyNoInput, openCodeNarrow
	case hint != "":
		return box, NotReadyNoInput, hint
	}
	row := l.cursorRow()
	if !l.cursor || row < box.top || row >= box.top+len(box.text) || l.x < box.col+openCodeTextIndent {
		return box, NotReadyMenu, openCodeOver
	}
	return box, Ready, ""
}

func (l openCodeLook) typed(box openCodeBox) (string, bool) {
	text := box.typed()
	if text == "" {
		return "", true
	}
	if len(box.text) != 1 && strings.TrimSpace(strings.Join(box.text[1:], "")) != "" || !strings.HasPrefix(box.text[0], openCodePlaceholder) {
		return text, true
	}
	muted, base, ok := l.metaColours(box)
	if !ok || muted == base || box.top >= len(l.cells) {
		return "", false
	}
	for _, c := range l.cells[box.top][min(len(l.cells[box.top]), box.col+1):] {
		if c.r != ' ' && c.fg != muted {
			return text, true
		}
	}
	return "", true
}

func openCodeReady(l openCodeLook) (NotReady, string) {
	box, r, why := l.atBox()
	if r != Ready {
		return r, why
	}
	if typed, found := l.typed(box); !found {
		return NotReadyNoInput, openCodeHint
	} else if typed != "" {
		return NotReadyNoInput, openCodeTyped
	}
	if why := l.atTop(); why != "" {
		return NotReadyMenu, why
	}
	return Ready, ""
}

func openCodeQuitReady(l openCodeLook) string {
	_, r, why := l.atBox()
	switch r {
	case Ready:
	case NotReadyAsking:
		return "it is asking a question"
	case NotReadyWorking:
		return "it is working"
	case NotReadyMenu:
		return why
	default:
		if _, plain, _ := openCodeAtBox(l.rows); plain == Ready {
			return why
		}
		return "its input box is not on screen"
	}
	_, why = openCodeReady(l)
	if why == openCodeTyped {
		if typed, read := l.notHint(); read && typed == "" {
			return l.atTop()
		}
	}
	return why
}

func (l openCodeLook) atTop() string {
	if box, ok := openCodeFindBox(l.rows); !ok || l.cursorRow() != box.top || l.x != box.col+openCodeTextIndent {
		return openCodeNotAtTop
	}
	return ""
}

func (l openCodeLook) box() (openCodeBox, bool) {
	if box, ok := openCodeFindBox(l.rows); ok {
		return box, true
	}
	return openCodeBoxUnderList(l.rows)
}

func (l openCodeLook) lastRow(ends string) (line string, at int, open, ok bool) {
	box, found := l.box()
	muted, base, read := l.metaColours(box)
	at = box.top + len(box.text) - 1
	if !found || !read || muted == base || at < 0 || at >= len(l.rows) || !strings.HasSuffix(strings.TrimSpace(typedIn(l.cells[at], box, muted)), ends) {
		return "", 0, false, false
	}
	row, end := []rune(l.rows[at]), box.col+1+box.width
	if len(row) > end && strings.TrimSpace(string(row[end:])) != "" {
		return string(row[:end]), at, true, true
	}
	return strings.TrimRight(string(row), " "), at, false, true
}

func (l openCodeLook) notHint() (string, bool) {
	box, ok := l.box()
	if !ok {
		return "", false
	}
	muted, base, ok := l.metaColours(box)
	if !ok || muted == base || box.top+len(box.text) > len(l.cells) {
		return "", false
	}
	parts := make([]string, len(box.text))
	for i := range parts {
		parts[i] = typedIn(l.cells[box.top+i], box, muted)
	}
	return strings.TrimSpace(strings.Join(parts, " ")), true
}

func typedIn(row []openCodeCell, box openCodeBox, muted string) string {
	var b strings.Builder
	for _, c := range row[min(len(row), box.col+1):min(len(row), box.col+1+box.width)] {
		if c.fg != muted {
			b.WriteRune(c.r)
		}
	}
	return b.String()
}

func openCodeSpace(r rune) bool {
	return r != 0x85 && (unicode.IsSpace(r) || r == 0xfeff)
}

func openCodeLines(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

func openCodeUnits(text string) int {
	n := 0
	for _, r := range text {
		n++
		if r > 0xffff {
			n++
		}
	}
	return n
}

func openCodeStandIn(text string) string {
	t := strings.TrimFunc(openCodeLines(text), openCodeSpace)
	lines := strings.Count(t, "\n") + 1
	if lines < 3 && openCodeUnits(t) <= openCodeStandInOver {
		return ""
	}
	return "[Pasted ~" + strconv.Itoa(lines) + " lines]"
}

func openCodeOpensList(text string) bool {
	t := openCodeLines(text)
	at := strings.LastIndex(t, "@")
	if at < 0 || openCodeStandIn(text) != "" {
		return false
	}
	if at > 0 {
		if r, _ := utf8.DecodeLastRuneInString(t[:at]); !openCodeSpace(r) {
			return false
		}
	}
	return !strings.ContainsFunc(t[at:], openCodeSpace)
}

func openCodePathWords(text string) []string {
	var words []string
	var cur strings.Builder
	quote, escaped := rune(0), false
	for _, r := range text {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '\'' || r == '"'):
			quote = r
		case r == '\\' && quote != '\'':
			escaped = true
		case quote == 0 && openCodeSpace(r):
			if cur.Len() > 0 {
				words = append(words, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		words = append(words, cur.String())
	}
	return words
}

func openCodeAttaches(text string) bool {
	words := openCodePathWords(openCodeLines(text))
	for _, w := range words {
		w = strings.ToLower(w)
		if !slices.ContainsFunc(openCodeAttachKinds, func(ext string) bool { return strings.HasSuffix(w, ext) && len(w) > len(ext) }) {
			return false
		}
	}
	return len(words) > 0
}

func OpenCodeReplyProblem(text string) string {
	cleaned, _ := CleanMessage(text)
	return openCodeTextProblem(cleaned)
}

func openCodeTextProblem(text string) string {
	switch {
	case openCodeExitWord(text) != "":
		return strconv.Quote(openCodeExitWord(text)) + " would quit OpenCode; reply from the agent itself, or press d to end it"
	case openCodeAttaches(text):
		return "names only pictures or PDFs, which OpenCode would attach as files instead of sending the words; send it from its pane"
	case openCodeOpensList(text):
		return "ends in a word that starts with @, which opens OpenCode's list of files over its box; add a word after it, or send it from its pane"
	}
	return ""
}

func openCodePasted(l openCodeLook, text string) bool {
	box, r, _ := l.atBox()
	if r != Ready {
		return false
	}
	got := noSpace(box.typed())
	if got == "" {
		return false
	}
	if s := openCodeStandIn(text); s != "" && got == noSpace(s) {
		return true
	}
	return got == noSpace(text)
}

func openCodeStillAtBox(l openCodeLook) bool {
	_, r, _ := openCodeAtBox(l.rows)
	return r == Ready
}

func openCodeExitWord(text string) string {
	t := strings.TrimSpace(text)
	for _, w := range openCodeExitWords {
		if t == w {
			return w
		}
	}
	return ""
}

func openCodeRowWords(row []openCodeCell, from, to int) (first, second string, ok bool) {
	var words []string
	var fgs []string
	in := false
	gap := 0
	for i := from; i < min(len(row), to); i++ {
		c := row[i]
		switch {
		case c.r == ' ':
			gap++
			in = false
		case !in && (len(words) == 0 || gap >= 2):
			words = append(words, string(c.r))
			fgs = append(fgs, c.fg)
			in, gap = true, 0
		default:
			in, gap = true, 0
		}
	}
	if len(fgs) < 2 {
		return "", "", false
	}
	return fgs[0], fgs[1], true
}

func openCodeQuitPicked(l openCodeLook, typed, shows string) bool {
	rule, width := openCodeLastRule(l.rows)
	if rule < 3 || len(l.cells) != len(l.rows) {
		return false
	}
	col := openCodeIndent(l.rows[rule])
	type entry struct {
		at       int
		bg       string
		sameFg   bool
		readable bool
	}
	var list []entry
	for i := rule - 1; i >= 0; i-- {
		t, ok := openCodeBordered(l.rows[i], col, width)
		if !ok {
			break
		}
		if !strings.HasSuffix(t, openCodeBoxBorder) || !strings.HasPrefix(t, " ") || strings.HasPrefix(t, "  ") || len(l.cells[i]) <= col+1 {
			continue
		}
		display, words, ok := openCodeRowWords(l.cells[i], col+1, col+width)
		list = append(list, entry{at: i, bg: l.cells[i][col+1].bg, sameFg: ok && display == words, readable: ok})
	}
	if len(list) < 2 {
		return false
	}
	picked := -1
	for k, e := range list {
		if !e.readable || !e.sameFg {
			continue
		}
		other := list[(k+1)%len(list)].bg
		alone := other != e.bg
		for j, o := range list {
			if j != k && (!o.readable || o.sameFg || o.bg != other) {
				alone = false
			}
		}
		if alone {
			if picked >= 0 {
				return false
			}
			picked = e.at
		}
	}
	if picked < 0 {
		return false
	}
	t, _ := openCodeBordered(l.rows[picked], col, width)
	rest, ok := strings.CutPrefix(strings.TrimSpace(strings.TrimSuffix(t, openCodeBoxBorder)), typed)
	return ok && strings.HasPrefix(rest, " ") && strings.HasPrefix(strings.TrimSpace(rest), shows)
}

const (
	OpenCodeAsksWhy    = "OpenCode is asking a question"
	OpenCodeDraftWhy   = GrokDraftWhy
	OpenCodeUnreadWhy  = "Arbor can't read OpenCode's screen as idle at an empty box"
	OpenCodeDialogWhy  = "a dialog or list is open in OpenCode"
	OpenCodeWorkingWhy = "OpenCode is working"
	OpenCodeHalfKeyWhy = "OpenCode waits for a second key, or draws its hint like typed text"
	OpenCodeHintWhy    = "OpenCode draws its hint like typed text, so Arbor can't tell a draft"
	OpenCodeNarrowWhy  = "OpenCode's pane is " + OpenCodeTooNarrow
	OpenCodeShellWhy   = "OpenCode is in its shell mode; press Esc in it to leave it"
	openCodeShellKeys  = "esc exit shell mode"
)

func OpenCodeNotIdle(screen string) string {
	box, r, _ := openCodeAtBox(openCodePlainRows(screen))
	switch r {
	case NotReadyWorking:
		return OpenCodeWorkingWhy
	case NotReadyAsking:
		return OpenCodeAsksWhy
	case Ready:
		if openCodeBoxEmpty(box) {
			return ""
		}
		return OpenCodeDraftWhy
	case NotReadyRefused, NotReadyMenu, NotReadyNoInput:
	}
	return OpenCodeUnreadWhy
}

func openCodeRestWhy(screen string) string {
	why := OpenCodeNotIdle(screen)
	if why != OpenCodeUnreadWhy {
		return why
	}
	switch _, plain := OpenCodeReadiness(screen); plain {
	case OpenCodeDialogWhy, OpenCodeNarrowWhy, OpenCodeShellWhy, BoxHeldWhy:
		return plain
	}
	return why
}

func OpenCodeHomeIdle(screen string) bool {
	rows := openCodePlainRows(screen)
	box, r, _ := openCodeAtBox(rows)
	if r != Ready || !openCodeBoxEmpty(box) {
		return false
	}
	for _, row := range rows[:max(box.top-1, 0)] {
		if row = strings.TrimSpace(row); row != "" && strings.Trim(row, openCodeLogoRunes) == "" {
			return true
		}
	}
	return false
}

func openCodeBoxEmpty(box openCodeBox) bool {
	text := box.typed()
	if text == "" {
		return true
	}
	return strings.HasPrefix(box.text[0], openCodePlaceholder) && strings.TrimSpace(strings.Join(box.text[1:], "")) == ""
}

func OpenCodeIdleAtEmptyBox(screen string) bool {
	box, r, _ := openCodeAtBox(openCodePlainRows(screen))
	return r == Ready && openCodeBoxEmpty(box)
}
