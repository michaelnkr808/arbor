package ui

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// This file draws Home, the pages, and the Guide.
//
// The idea in plain words: Home is Arbor's front door and menu, a screen of
// its own that fills the whole window: the logo (logo.go), a line on what
// needs you, and the menu of the places Arbor has (the list of agents first),
// each a lowercase name with a few grey words on it, the selected one on a bar
// in the accent colour, darkened into the background. Every place opened from it (Settings, the Guide, the key list ...)
// is a full-window page too, with a title line ("arbor › Settings") at the
// top. The Guide is a short plain-words guide drawn from docs/guide.md, the
// same text GitHub readers see. All of it uses the look of the rest of Arbor
// (theme.go).

// HomePlace is one row of Home's menu: its name, the key or palette word
// that opens it from the list, and a few words on what it is.
type HomePlace struct {
	Name, Key, Does string
}

// HomeView is what Home draws.
type HomeView struct {
	// Needs is the line on what needs you (naming the agents); NeedsYou
	// draws its dot in the attention colour (something does).
	Needs    string
	NeedsYou bool
	// Notes are lines under it, none usually: what Arbor says about itself
	// (Claude Code not ready, agents a restart stopped).
	Notes []string
	// Places is the menu; Cursor is the selected row in it.
	Places []HomePlace
	Cursor int
	// Foot is the rows under the rule: the keys, or the notice or question
	// that takes their place (drawn by the caller).
	Foot []string
}

// homeNameW is the width of a place's name column; homeMargin the least
// margin on the left; homeBlockMost the widest the centred block gets.
const (
	homeNameW     = 12
	homeMargin    = 2
	homeBlockMost = 78
)

// homeBlock is the left offset and the width of the block Home draws in a
// window width columns wide: centred, with at least homeMargin either side.
func homeBlock(width int) (left, blockW int) {
	blockW = max(10, min(homeBlockMost, width-2*homeMargin))
	return max(homeMargin, (width-blockW)/2), blockW
}

func HomeNoteWidth(width int) int {
	_, w := homeBlock(width)
	return w
}

// homeAccent is the colour of Home's ">" and tree mark: the accent.
func homeAccent() lipgloss.Color { return ThemeAccent }

// homeSelectedBG is the bar behind the selected place: the accent mixed about
// a third of the way into the background, so it is dark on a dark background
// and pale on a light one (the name stays readable either way) and follows
// the accent; the theme's own selected colour when either is not a hex colour.
func homeSelectedBG() lipgloss.Color {
	g, ok1 := parseHex(string(ThemeAccent))
	b, ok2 := parseHex(string(ThemeBG))
	if !ok1 || !ok2 {
		if ThemeSelected == "" {
			return selectedReverse
		}
		return ThemeSelected
	}
	return blend(b, g, 0.30).color()
}

// RenderHomePage draws Home over the whole window, width columns by height
// rows: the logo, what needs you, the menu, a thin rule and the foot (the
// hints, HomeHint). What does not fit goes in this order: the tree
// mark, the big letters (for the small ones, then the plain word), the blank
// rows; then the menu scrolls so the selected place is always on screen.
func RenderHomePage(v HomeView, width, height int) []string {
	lines, _ := RenderHomeSpots(v, width, height)
	return lines
}

type HomeSpot struct{ Place, Foot int }

func RenderHomeSpots(v HomeView, width, height int) ([]string, []HomeSpot) {
	plan := homePlan(v, width, height)
	lines := make([]string, len(plan))
	spots := make([]HomeSpot, len(plan))
	for i, l := range plan {
		lines[i], spots[i] = l.text, HomeSpot{Place: l.place, Foot: l.foot}
	}
	return lines, spots
}

type homeLine struct {
	text        string
	place, foot int
}

func homePlan(v HomeView, width, height int) []homeLine {
	left, cw := homeBlock(width)
	pad := ThemeOn(ThemeText).Render(strings.Repeat(" ", left))
	plain := func(s string) homeLine { return homeLine{text: s, place: -1, foot: -1} }
	row := func(s string) homeLine { return plain(ThemePad(pad+s, width, "")) }
	blank := plain(ThemePad("", width, ""))

	type plan struct {
		logo   LogoSize
		blanks bool
	}
	plans := []plan{{LogoBig, true}, {LogoNoMark, true}, {LogoSmall, true}, {LogoPlain, true}, {LogoPlain, false}}
	extra := len(v.Notes)
	need := func(p plan) int {
		n := LogoRows(LogoFits(cw, p.logo)) + 1 + extra + len(v.Places) + 1 + len(v.Foot) // logo, needs line, note, menu, rule, foot
		if p.blanks {
			n += 3 // under the logo, under the needs line, above the rule
		}
		return n
	}
	pick := plans[len(plans)-1]
	for _, p := range plans {
		if p.logo < LogoFits(cw, LogoBig) && p.logo != LogoPlain {
			continue // a bigger logo than the width allows
		}
		if need(p) <= height {
			pick = p
			break
		}
	}

	var lines []homeLine
	for _, l := range RenderLogo(LogoFits(cw, pick.logo), left, width) {
		lines = append(lines, plain(l))
	}
	if pick.blanks {
		lines = append(lines, blank)
	}
	needs := ThemeOn(ThemeDim).Render(v.Needs)
	if v.NeedsYou {
		needs = ThemeOn(ThemeNeeds).Render("●") + ThemeOn(ThemeText).Render(" "+v.Needs)
	}
	lines = append(lines, row(ansi.Truncate(needs, cw, "…")))
	for _, n := range v.Notes {
		lines = append(lines, row(ansi.Truncate(ThemeOn(ThemeNeeds).Render(n), cw, "…")))
	}
	if pick.blanks {
		lines = append(lines, blank)
	}

	// The menu, scrolled so the selected place shows, then a blank row, the
	// rule and the foot: right under the menu on a tall window, and pinned to
	// the bottom (the menu scrolling) on a short one.
	gap := 0
	if pick.blanks {
		gap = 1
	}
	// The rule and the foot (the keys, or a question that needs its y/n) are
	// never cut: a window too short for the rest loses the top first.
	tail := []homeLine{plain(ThemePad(pad+ThemeOn(ThemeBorder).Render(strings.Repeat("─", cw)), width, ""))}
	for i, f := range v.Foot {
		tail = append(tail, homeLine{text: f, place: -1, foot: i})
	}
	if len(tail) > height {
		return tail[len(tail)-height:]
	}
	for len(lines)+len(tail)+gap+1 > height && len(lines) > 0 {
		lines = lines[1:]
	}
	room := max(1, height-len(lines)-len(tail)-gap)
	menu := make([]homeLine, len(v.Places))
	for i, p := range v.Places {
		menu[i] = homeLine{text: ThemePad(pad+homePlaceRow(p, cw, i == v.Cursor), width, ""), place: i, foot: -1}
	}
	top := 0
	if v.Cursor >= room {
		top = min(v.Cursor-room+1, max(0, len(menu)-room))
	}
	lines = append(lines, menu[top:min(len(menu), top+room)]...)
	if gap == 1 && len(lines)+len(tail)+1 <= height {
		lines = append(lines, blank)
	}
	lines = append(lines, tail...)
	// A tall window gets a top margin of a quarter of its spare rows, so Home
	// does not hug the top; a short one stays compact.
	if spare := height - len(lines); spare > 0 {
		margin := make([]homeLine, spare/4)
		for i := range margin {
			margin[i] = blank
		}
		lines = append(margin, lines...)
	}
	for len(lines) < height {
		lines = append(lines, blank)
	}
	return lines[len(lines)-height:]
}

// HomeFoot lines a notice or question up with Home's menu: the rows come from
// the bottom line (drawn for a window of the width HomeFootWidth gives, each
// starting with one space), and are moved to Home's left edge.
func HomeFoot(rows []string, width int) []string {
	left, cw := homeBlock(width)
	pad := ThemeOn(ThemeText).Render(strings.Repeat(" ", left))
	out := make([]string, len(rows))
	for i, r := range rows {
		if strings.HasPrefix(ansi.Strip(r), " ") {
			r = strings.Replace(r, " ", "", 1) // the bottom line's own one-space margin
		}
		out[i] = ThemePad(ansi.Truncate(pad+r, left+cw, "…"), width, "")
	}
	return out
}

// HomeFootWidth is the width the notice under Home's rule wraps in.
func HomeFootWidth(width int) int {
	_, cw := homeBlock(width)
	return cw + 1 // the bottom line keeps one space before its text, which HomeFoot takes off
}

// HomeHint is the keys line under Home's rule. esc says where Esc goes ("the
// list", or "the inbox" when Home was opened from there); with needs, W (the
// next agent that needs you) is named too. A narrow window gets shorter words
// (and then bare keys) so every key shows whole, never a cut word.
func HomeHint(width int, esc string, needs bool) string {
	left, cw := homeBlock(width)
	where := strings.TrimPrefix(esc, "the ")
	tiers := [][][2]string{
		{{"↑↓", "move"}, {"Enter", "open"}, {"Tab", "inbox"}, {"W", "who needs you"}, {"?", "keys"}, {"Esc", "to " + esc}},
		{{"↑↓", "move"}, {"Enter", "open"}, {"Tab", "inbox"}, {"W", "next"}, {"?", "keys"}, {"Esc", where}},
		{{"↑↓", ""}, {"Enter", ""}, {"Tab", ""}, {"W", ""}, {"?", ""}, {"Esc", where}},
		{{"↑↓", ""}, {"Enter", ""}, {"Tab", ""}, {"W", ""}, {"?", ""}, {"Esc", ""}},
	}
	var line string
	for _, keys := range tiers {
		var parts []string
		plain := make([]string, 0, len(keys))
		for _, k := range keys {
			if k[0] == "W" && !needs {
				continue
			}
			p, word := ThemeOn(ThemeText).Render(k[0]), ""
			if k[1] != "" {
				p += ThemeOn(ThemeDim).Render(" " + k[1])
				word = " " + k[1]
			}
			parts = append(parts, p)
			plain = append(plain, k[0]+word)
		}
		sep := "   "
		if len(plain) > 0 && ansi.StringWidth(strings.Join(plain, sep)) > cw {
			sep = "  "
		}
		line = strings.Join(parts, ThemeOn(ThemeText).Render(sep))
		if ansi.StringWidth(strings.Join(plain, sep)) <= cw {
			break
		}
	}
	line = ThemeOn(ThemeText).Render(strings.Repeat(" ", left)) + line
	return ThemePad(ansi.Truncate(line, left+cw, "…"), width, "")
}

// homePlaceRow is one place, cw columns wide: an accent ">" and the name in
// bold, then what it is, dim; the selected one on a dark accent bar.
func homePlaceRow(p HomePlace, cw int, selected bool) string {
	bg := ThemeBG
	mark := "   "
	nameSt := ThemeOn(ThemeText).Bold(true)
	if selected {
		bg = homeSelectedBG()
		mark = ""
	}
	dimSt := ThemeOn(ThemeDim).Background(bg)
	nameSt = nameSt.Background(bg)
	var row string
	if selected {
		row = lipgloss.NewStyle().Foreground(homeAccent()).Bold(true).Background(bg).Render(" > ")
	} else {
		row = ThemeOn(ThemeText).Background(bg).Render(mark)
	}
	row += nameSt.Render(padTo(strings.ToLower(p.Name), homeNameW)) + dimSt.Render(ansi.Truncate(p.Does, max(0, cw-3-homeNameW), "…"))
	return ThemePad(row, cw, bg)
}

// padTo pads s with spaces to n columns (a longer s gets one space after it).
func padTo(s string, n int) string {
	return s + strings.Repeat(" ", max(1, n-ansi.StringWidth(s)))
}

// wrapPlain wraps plain text at width columns, on spaces.
func wrapPlain(s string, width int) []string {
	return strings.Split(ansi.Wrap(s, width, ""), "\n")
}

// ---- pages ----

// PageTitle is a page's title line: "arbor › Settings", then extra (what
// the page is about, a project's name say) dim, width columns wide.
func PageTitle(name, extra string, width int) string {
	s := ThemeOn(ThemeAccent).Bold(true).Render(" arbor") + ThemeOn(ThemeDim).Render(" › ") + ThemeOn(ThemeText).Bold(true).Render(name)
	if extra != "" {
		s += ThemeOn(ThemeDim).Render("  " + extra)
	}
	return ThemePad(ansi.Truncate(s, width, "…"), width, "")
}

// RenderPage draws a page's body under its title line: the text in a box
// the whole width, height rows in all (the title line included).
const PageBodyX, PageBodyY = 1, 2

func RenderPage(name, extra, text string, width, height int) string {
	inner := max(1, width-2)
	boxH := max(1, height-3)
	return PageTitle(name, extra, width) + "\n" + ThemeBox(panelLines(text, inner, boxH), inner, "", false)
}

// ---- the Guide ----

// guideSpan is a run of the Guide's text: plain, or a key or command (code,
// drawn in the accent colour).
type guideSpan struct {
	text string
	code bool
}

// GuideCode is one key, command or name the Guide writes as code, with the
// section it is in. The Guide's test checks each one against the key tables.
type GuideCode struct {
	Section, Text string
}

// GuideCodes lists every code span of the Guide's Markdown, in order.
func GuideCodes(md string) []GuideCode {
	var out []GuideCode
	section := ""
	for _, line := range strings.Split(md, "\n") {
		if h, ok := strings.CutPrefix(line, "## "); ok {
			section = strings.TrimSpace(h)
			continue
		}
		for _, s := range guideSpans(line) {
			if s.code {
				out = append(out, GuideCode{Section: section, Text: s.text})
			}
		}
	}
	return out
}

// guideSpans splits one line of Markdown into plain and code runs. A code
// span opens with a run of backticks and closes with a run of the same
// length (so a backtick itself is written as two backticks, a space, the
// backtick, a space and two backticks); one space just inside each end is
// dropped, as Markdown does. Links ([text](target)) keep only their text.
func guideSpans(line string) []guideSpan {
	var out []guideSpan
	plain := func(s string) {
		if s == "" {
			return
		}
		s = guideLinks(s)
		if n := len(out); n > 0 && !out[n-1].code {
			out[n-1].text += s
			return
		}
		out = append(out, guideSpan{text: s})
	}
	for line != "" {
		i := strings.IndexByte(line, '`')
		if i < 0 {
			plain(line)
			break
		}
		plain(line[:i])
		rest := line[i:]
		n := len(rest) - len(strings.TrimLeft(rest, "`"))
		fence := rest[:n]
		end := strings.Index(rest[n:], fence)
		// The closing run must be exactly as long as the opening one.
		for end >= 0 && n+end+n < len(rest) && rest[n+end+n] == '`' {
			next := strings.Index(rest[n+end+n:], fence)
			if next < 0 {
				end = -1
				break
			}
			end += n + next
		}
		if end < 0 {
			plain(fence)
			line = rest[n:]
			continue
		}
		code := rest[n : n+end]
		if len(code) >= 2 && code[0] == ' ' && code[len(code)-1] == ' ' && strings.TrimSpace(code) != "" {
			code = code[1 : len(code)-1]
		}
		out = append(out, guideSpan{text: code, code: true})
		line = rest[n+end+n:]
	}
	return out
}

// guideLinks turns [text](target) into text.
func guideLinks(s string) string {
	for {
		open := strings.Index(s, "[")
		if open < 0 {
			return s
		}
		mid := strings.Index(s[open:], "](")
		if mid < 0 {
			return s
		}
		close := strings.Index(s[open+mid:], ")")
		if close < 0 {
			return s
		}
		s = s[:open] + s[open+1:open+mid] + s[open+mid+close+1:]
	}
}

// guideWord is one word of a line being wrapped, and whether it is code.
type guideWord struct {
	text string
	code bool
	// glue is true when the word follows the one before with no space (a
	// comma after a key, say).
	glue bool
}

// guideWords splits spans into words for wrapping.
func guideWords(spans []guideSpan) []guideWord {
	var out []guideWord
	spaceBefore := true
	for _, s := range spans {
		if s.code {
			out = append(out, guideWord{text: s.text, code: true, glue: !spaceBefore && len(out) > 0})
			spaceBefore = false
			continue
		}
		text := s.text
		lead := strings.HasPrefix(text, " ")
		fields := strings.Fields(text)
		for i, f := range fields {
			glue := i == 0 && !lead && !spaceBefore && len(out) > 0
			out = append(out, guideWord{text: f, glue: glue})
		}
		spaceBefore = strings.HasSuffix(text, " ")
		if len(fields) == 0 && text != "" {
			spaceBefore = true
		}
	}
	return out
}

// guideWrap lays words out in lines of at most width columns, the first line
// starting with first and the others with indent (a bullet's hanging indent).
func guideWrap(words []guideWord, width int, first, indent string, base guideStyle) []string {
	var lines []string
	cur, curW := base.plain(first), ansi.StringWidth(first)
	empty := true
	for _, w := range words {
		ww := ansi.StringWidth(w.text)
		sep := " "
		if w.glue || empty {
			sep = ""
		}
		if !empty && !w.glue && curW+1+ww > width {
			lines = append(lines, cur)
			cur, curW, sep = base.plain(indent), ansi.StringWidth(indent), ""
		}
		piece := base.plain(w.text)
		if w.code {
			piece = ThemeOn(ThemeAccent).Render(w.text)
		}
		cur += base.plain(sep) + piece
		curW += ansi.StringWidth(sep) + ww
		empty = false
	}
	return append(lines, cur)
}

// guideStyle is how a block's plain words are drawn.
type guideStyle int

const (
	guideBody guideStyle = iota
	guideHeading
	guideTitle
)

func (g guideStyle) plain(s string) string {
	if s == "" {
		return ""
	}
	switch g {
	case guideHeading:
		return HeadingStyle.Render(s)
	case guideTitle:
		return ThemeOn(ThemeAccent).Bold(true).Render(s)
	case guideBody:
		// plain text
	}
	return ThemeOn(ThemeText).Render(s)
}

// GuideLine is one drawn line of the Guide, and the section heading it
// starts ("" for any other line).
type GuideLine struct {
	Text    string
	Section string
}

// GuideLines turns the Guide's Markdown into lines width columns wide:
// headings, paragraphs (lines joined until a blank one, as Markdown does),
// bullets and numbered steps with a hanging indent, and code in the accent
// colour. Every line is padded on the theme background.
func GuideLines(md string, width int) []GuideLine {
	md = strings.Replace(md, GuideHotkeysMarker, GuideHotkeys(), 1)
	inner := max(10, width-2)
	var out []GuideLine
	add := func(text, section string) {
		out = append(out, GuideLine{Text: ThemePad(" "+text, width, ""), Section: section})
	}
	blank := func() {
		if len(out) > 0 && strings.TrimSpace(ansi.Strip(out[len(out)-1].Text)) != "" {
			out = append(out, GuideLine{Text: ThemePad("", width, "")})
		}
	}
	var para []string
	flush := func() {
		if len(para) == 0 {
			return
		}
		for _, l := range guideWrap(guideWords(guideSpans(strings.Join(para, " "))), inner, "", "", guideBody) {
			add(l, "")
		}
		para = nil
	}
	item := -1 // the index in out of the list item being continued, -1 for none
	var itemText, itemMark string
	flushItem := func() {
		if item < 0 {
			return
		}
		out = out[:item]
		pad := strings.Repeat(" ", utf8.RuneCountInString(itemMark))
		for _, l := range guideWrap(guideWords(guideSpans(itemText)), inner, itemMark, pad, guideBody) {
			add(l, "")
		}
		item = -1
	}
	for _, raw := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		line := strings.TrimRight(raw, " ")
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			flush()
			flushItem()
			blank()
		case strings.HasPrefix(trimmed, "# "):
			flush()
			flushItem()
			for _, l := range guideWrap(guideWords(guideSpans(strings.TrimPrefix(trimmed, "# "))), inner, "", "", guideTitle) {
				add(l, "")
			}
		case strings.HasPrefix(trimmed, "## "):
			flush()
			flushItem()
			blank()
			name := strings.TrimPrefix(trimmed, "## ")
			for i, l := range guideWrap(guideWords(guideSpans(name)), inner, "", "", guideHeading) {
				section := ""
				if i == 0 {
					section = name
				}
				add(l, section)
			}
		case strings.HasPrefix(trimmed, "### "):
			// A sub-heading: drawn as a heading but not a section, so n and p
			// still step between the "##" sections.
			flush()
			flushItem()
			blank()
			for _, l := range guideWrap(guideWords(guideSpans(strings.TrimPrefix(trimmed, "### "))), inner, "", "", guideHeading) {
				add(l, "")
			}
		case guideListMark(trimmed) != "":
			flush()
			flushItem()
			mark := guideListMark(trimmed)
			item, itemText = len(out), strings.TrimSpace(trimmed[len(mark):])
			itemMark = mark
			if strings.HasPrefix(mark, "-") || strings.HasPrefix(mark, "*") {
				itemMark = "• "
			}
			add("", "") // a placeholder; flushItem draws the item in its place
		case item >= 0 && strings.HasPrefix(line, "  "):
			itemText += " " + trimmed // the item goes on, indented
		default:
			flushItem()
			para = append(para, trimmed)
		}
	}
	flush()
	flushItem()
	for len(out) > 0 && strings.TrimSpace(ansi.Strip(out[len(out)-1].Text)) == "" {
		out = out[:len(out)-1]
	}
	return out
}

// guideListMark is the marker a list item starts with ("- ", "1. "), or "".
func guideListMark(s string) string {
	if strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "* ") {
		return s[:2]
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > 0 && i+1 < len(s) && s[i] == '.' && s[i+1] == ' ' {
		return s[:i+2]
	}
	return ""
}

// RenderGuide draws the Guide's lines from top, height rows of width
// columns. The last row says where you are and the keys, so it is never cut;
// back says Esc goes back to Home (else it closes the Guide).
func RenderGuide(lines []GuideLine, top, width, height int, back bool) []string {
	body := max(1, height-1)
	top = GuideClamp(top, len(lines), height)
	var out []string
	for i := top; i < len(lines) && len(out) < body; i++ {
		out = append(out, lines[i].Text)
	}
	for len(out) < body {
		out = append(out, ThemePad("", width, ""))
	}
	where := "all of it"
	if len(lines) > body {
		switch {
		case top == 0:
			where = "top"
		case top+body >= len(lines):
			where = "end"
		default:
			where = strconv.Itoa(100*(top+body)/len(lines)) + "%"
		}
	}
	esc := "Esc closes"
	if back {
		esc = "Esc back"
	}
	foot := " " + where + " · j k scroll · ␣ b page · n p section · " + esc
	out = append(out, ThemePad(ThemeOn(ThemeDim).Render(ansi.Truncate(foot, width, "…")), width, ""))
	return out[:height]
}

// GuideClamp keeps a scroll position inside the Guide: never past the line
// that puts the end on the last row.
func GuideClamp(top, total, height int) int {
	body := max(1, height-1)
	return max(0, min(top, total-body))
}

// GuideSectionAt is the index of the first line of the next (dir 1) or
// previous (dir -1) section from top, or top when there is none.
func GuideSectionAt(lines []GuideLine, top, dir int) int {
	for i := top + dir; i >= 0 && i < len(lines); i += dir {
		if lines[i].Section != "" {
			return i
		}
	}
	if dir < 0 {
		return 0
	}
	return top
}
