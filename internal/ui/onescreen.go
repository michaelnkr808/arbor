package ui

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// This file draws the one screen, built
// to mockup A ("A · Home layout"). The app package decides what is in the
// list (internal/app/onescreen.go); these functions only lay it out.
//
// The idea in plain words: one list of every project and its agents on the
// left, and on the right the real terminal of the agent you last opened. The
// right side is never drawn by Arbor while an agent is shown: it is that
// agent's own tmux pane, placed beside Arbor's pane by the existing
// show-beside swap (internal/tmuxdesk/sidebar.go). So there are two layouts:
//
//	nothing shown   the whole terminal is Arbor's: the list (about a third,
//	                at least 30 columns) and a short welcome on the right,
//	                then one bottom line.
//	agent shown     Arbor's pane is only the list, filling its pane (tmux
//	                gave that pane its width), then the same bottom line.
//
// Both are: a rounded box per pane (a title in the top border), and under them
// one bottom line (count of who needs you, three to five keys, ": more").
//
// A list row, left to right (inner width w; "▎" is the selected row's accent
// bar and takes the margin column):
//
//	margin | "  └ " per nesting level | letter | dot | name ....... state word | pad
//
// The letter column is one column wide, or two while some agent on the list
// has a two-letter label (OF); a single letter is then followed by a space.
//
// The name takes whatever the other parts leave and is cut from the middle only
// when it does not fit. The selected row gets a one-line summary under it.

// OneMinListWidth is the narrowest the list gets.
const OneMinListWidth = 30

// OneClass is how a row's state is coloured.
type OneClass int

// The classes of state. They carry the dot and the colour; the words come from
// the caller ("asks", "work", "idle", "done").
const (
	OneIdle     OneClass = iota // idle, ended: dim
	OneNeedsYou                 // needs you: amber-orange
	OneWorking                  // working: blue
)

// OneKind is what a list line is.
type OneKind int

// The kinds of line.
const (
	OneBlank     OneKind = iota // an empty line between projects
	OneNeedsHead                // "needs you · N", the pinned section's heading
	OneProject                  // a project's heading (bold name)
	OneAgent                    // an agent (letter, dot, name, state word)
	OneNote                     // a dim line: the workers line, "▸ other"
)

// OneRow is one line of the one-screen list.
type OneRow struct {
	Kind   OneKind
	Letter string // the agent's letter; "" for a row without one
	Name   string // the project, agent or note text
	Tag    string
	// Where is the project's name on a pinned row, drawn dim at the right where
	// the state word goes on a normal row.
	Where string
	State string // the short state word: asks, work, idle, done
	// Context is the agent's context size ("237k"), drawn dim just before the
	// state word; "" when it is not known. ContextTone colours it (see
	// ContextTone); "" means dim.
	Context     string
	ContextTone lipgloss.Color
	Class       OneClass // colours the dot and the state word
	Warn        bool
	KeepState   bool
	Ended       bool
	// Depth is how deep the row is nested under an agent: 0 is top level, 1 and
	// more are drawn after "└".
	Depth int
	// Mid is true on a nested row that has a later sibling under the same
	// parent: it is drawn with a tee and only the last child gets the corner.
	Mid bool
	// Tree puts "└ " after the indent of a note (a note under its agent).
	Tree    bool
	Fold    string // "▸" or "▾" before a project, note or agent name; "" for none
	Swap    string
	Summary string // a folded project's summary ("3 agents · needs you"), drawn dim at the right
	// ShortSummary is drawn instead of Summary when that does not fit ("3 · 1
	// needs you"); "" leaves the right side empty then.
	ShortSummary string
	Selected     bool
	Under        string // the selected row's one-line summary, drawn under it
	// Catch is the agent's catch-up line, drawn dim under its row: its recap or
	// its latest handoff ("← from planner: summary"), and CatchAge how long ago
	// ("5m"). "" for an agent with nothing to show. See RenderOneList for when it
	// is drawn.
	Catch, CatchAge string
	Lost            []string
	// Lead marks the agent that is its project's lead (it keeps the brief): a
	// small accent diamond after its name.
	Lead       bool
	Specialist bool
	// Held marks an agent with a message held for it (r while it worked;
	// agentsview/held.go): a pencil after its name, dim (HeldDraft) when
	// the message is not sent until r, Enter (older than a day, or the agent
	// changed).
	Held, HeldDraft bool
	// OldMCP marks a Claude agent that keeps an old list of Arbor's MCP
	// servers until it is restarted (agentsview/mcp_old.go): a dim mark after
	// its name.
	OldMCP bool
	// Mark is a short faint word after the name (a record of a program Arbor
	// does not know: "zzz · unknown program"). It is cut with "…" when the
	// row is narrow and left out before the name is cut; "" for none.
	Mark    string
	Program ProgramBadge
	// Faint draws the whole agent row dim: another machine's agent from a
	// report that is not fresh, or one of that machine's own terminals.
	Faint bool
	// Level is how deep the row's project sits inside other projects: a child
	// project's heading and rows are drawn one step in per level (see
	// LevelIndent for how a narrow list gives up the indent before the name).
	Level int

	Fade  float64
	Drawn *bool

	// letterW is how wide the letter column is in the list the row is drawn
	// in: the widest label on that list, so names stay in one column. 0 is
	// one column. RenderOneList sets it.
	letterW int
}

// letterCols is the letter column's width for these rows: one column, or two
// once some row carries a two-letter label.
func letterCols(rows []OneRow) int {
	w := 1
	for _, r := range rows {
		w = max(w, ansi.StringWidth(OneLine(r.Letter)))
	}
	return w
}

// letterWidth is the row's letter column width (at least one).
func (r OneRow) letterWidth() int { return max(1, r.letterW) }

// LevelIndent is how many columns a row at this project level is pushed in,
// in a list this wide: two per level, but never more than leaves the name
// room to read. A narrow list cuts the indent before it cuts names.
func LevelIndent(level, width int) int {
	if level <= 0 {
		return 0
	}
	return max(0, min(2*level, (width-16)/2))
}

// ContextTone is the colour of a context size: dim below wrap, amber (the
// accent) at or above wrap, needs-you orange at or above closeAt. A size that
// is not known (0 or less) stays dim.
func ContextTone(tokens, wrap, closeAt int) lipgloss.Color {
	switch {
	case tokens <= 0:
		return ThemeDim
	case tokens >= closeAt:
		return ThemeNeeds
	case tokens >= wrap:
		return ThemeAccent
	}
	return ThemeDim
}

// OneList is the left pane.
type OneList struct {
	Rows          []OneRow
	Width, Height int // inner size
	// HideSummaries draws no dim line under any row (the catch-up and the
	// selected row's last-said line), so every agent takes one line.
	HideSummaries bool
	Top           *int
	Place         string
}

// RenderOneList draws the list rows into exactly Height lines of Width columns.
// It scrolls so the selected row (and the summary under it) stays in view.
func RenderOneList(l OneList) []string {
	plan, start := oneListPlan(l)
	if l.Top != nil {
		*l.Top = start
	}
	lw := letterCols(l.Rows) // as wide as the widest label, so the names line up
	var lines []string
	for _, p := range plan[start:] {
		if len(lines) == l.Height {
			break
		}
		r := l.Rows[p.row]
		r.letterW = lw
		switch p.part {
		case oneLineLost:
			lines = append(lines, renderOneLost(r, l.Width))
		case oneLineCatch:
			lines = append(lines, renderOneCatch(r, l.Width))
		case oneLineUnder:
			lines = append(lines, renderOneUnder(r.Under, LevelIndent(r.Level, l.Width)+lw-1, l.Width))
		default:
			lines = append(lines, renderOneRow(r, l.Width))
		}
	}
	for len(lines) < l.Height {
		lines = append(lines, ThemePad("", l.Width, ""))
	}
	return lines
}

const (
	oneLineRow = iota
	oneLineLost
	oneLineCatch
	oneLineUnder
)

type oneListLine struct{ row, part int }

func oneListPlan(l OneList) (plan []oneListLine, start int) {
	// The catch-up lines go under every agent when they all fit with the rows,
	// and otherwise only under the selected one, so a long list never has to
	// scroll more than it did.
	showCatch := func(r OneRow) bool { return r.Catch != "" && !l.HideSummaries }
	showUnder := func(r OneRow) bool { return r.Selected && r.Under != "" && !l.HideSummaries }
	need := len(l.Rows)
	for _, r := range l.Rows {
		if len(r.Lost) > 0 {
			need++
		}
		if showCatch(r) {
			need++
		}
		if showUnder(r) {
			need++
		}
	}
	all := need <= l.Height
	selectedAt, below := -1, 0 // below: the lines under the selected row that belong to it
	for i, r := range l.Rows {
		if r.Selected {
			selectedAt = len(plan)
		}
		plan = append(plan, oneListLine{row: i})
		if len(r.Lost) > 0 {
			plan = append(plan, oneListLine{row: i, part: oneLineLost})
			if r.Selected {
				below++
			}
		}
		if showCatch(r) && (all || r.Selected) {
			plan = append(plan, oneListLine{row: i, part: oneLineCatch})
			if r.Selected {
				below++
			}
		}
		if showUnder(r) {
			plan = append(plan, oneListLine{row: i, part: oneLineUnder})
			below++
		}
	}
	// Scroll just far enough that the selected row and its lines show. With room
	// for only one line the selected row wins over the lines under it.
	if selectedAt >= 0 {
		need := selectedAt + 1
		if l.Height >= 2 {
			need += min(below, l.Height-1)
		}
		if need > l.Height {
			start = min(need-l.Height, len(plan))
		}
	}
	if l.Top != nil {
		start = placedStart(len(plan), l.Height, selectedAt, below, *l.Top, l.Place)
	}
	return plan, start
}

func OneListRowAt(l OneList, line int) int {
	plan, start := oneListPlan(l)
	if line < 0 || line >= l.Height || start+line >= len(plan) {
		return -1
	}
	return plan[start+line].row
}

func placedStart(total, height, selected, below, top int, place string) int {
	keep := 0
	if height >= 2 {
		keep = min(below, height-1)
	}
	if selected >= 0 {
		switch place {
		case "top":
			top = selected
		case "middle":
			top = selected - (height-1)/2
		case "bottom":
			top = selected + keep + 1 - height
		}
	}
	top = min(max(top, 0), max(total-1, 0))
	if selected >= 0 {
		if selected < top {
			top = selected
		}
		if end := selected + keep + 1; end > top+height {
			top = end - height
		}
	}
	return max(top, 0)
}

// MiddleCut shortens s to at most width columns by cutting from the middle, so
// both ends of a name stay readable ("encoder…sweep").
func MiddleCut(s string, width int) string {
	s = OneLine(s)
	if ansi.StringWidth(s) <= width {
		return s
	}
	if width <= 1 {
		return ansi.Truncate(s, max(width, 0), "")
	}
	// Count display columns, not runes: a wide character (CJK, emoji) takes two.
	head := width / 2
	tail := width - 1 - head
	for {
		out := ansi.Truncate(s, head, "") + "…" + ansi.TruncateLeft(s, ansi.StringWidth(s)-tail, "")
		if ansi.StringWidth(out) <= width || (head <= 0 && tail <= 0) {
			return out
		}
		if tail >= head {
			tail--
		} else {
			head--
		}
	}
}

// dotFor is the status dot of a class (mockup: ◐ needs you, ● working, ○ idle).
func dotFor(c OneClass, state string) (string, lipgloss.Color) {
	switch c {
	case OneNeedsYou:
		return "◐", ThemeNeeds
	case OneWorking:
		return "●", ThemeWorking
	case OneIdle:
		// the dim dots, below
	}
	switch state {
	case "done":
		return "·", ThemeDim
	case "failed": // ended, as done, in the colour of a failure
		return "·", ThemeKilled
	}
	return "○", ThemeDim
}

func renderOneRow(r OneRow, width int) string {
	bg, margin := rowLook(r.Selected)
	on := func(fg lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(fg).Background(bg) }
	// A child project's rows are pushed in; everything after that is laid
	// out in the columns that are left.
	full, in := width, LevelIndent(r.Level, width)
	width -= in
	indent := ""
	if in > 0 {
		indent = on(ThemeText).Render(strings.Repeat(" ", in))
	}
	pad := func(text string) string { return ThemePad(margin+indent+text, full, bg) }
	space := on(ThemeText).Render(" ")
	switch r.Kind {
	case OneBlank:
		return ThemePad("", full, "")
	case OneNeedsHead:
		if r.Drawn != nil {
			*r.Drawn = true
		}
		return pad(on(FadeColour(ThemeNeeds, r.Fade)).Render(MiddleCut(r.Name, max(1, width-2))))
	case OneProject:
		fold := ""
		if r.Fold != "" {
			fold = on(ThemeDim).Render(r.Fold + " ")
		}
		if r.Swap != "" {
			fold = on(ThemeAccent).Render(r.Swap) + fold
		}
		right := ""
		if r.Summary != "" {
			right = OneLine(r.Summary)
		}
		room := width - 2 - ansi.StringWidth(fold)
		if right != "" && ansi.StringWidth(r.Name)+2+ansi.StringWidth(right) > room {
			right = OneLine(r.ShortSummary)
		}
		if right != "" && ansi.StringWidth(r.Name)+2+ansi.StringWidth(right) > room {
			right = ""
		}
		name := on(ThemeText).Bold(true).Render(MiddleCut(r.Name, max(1, room-ansi.StringWidth(right)-boolInt(right != "")*2)))
		text := fold + name
		if right != "" {
			gap := max(2, width-1-ansi.StringWidth(ansi.Strip(text))-1-ansi.StringWidth(right))
			text += on(ThemeText).Render(strings.Repeat(" ", gap)) + on(ThemeDim).Render(right)
		}
		return pad(text)
	case OneNote:
		lead := strings.Repeat("  ", r.Depth)
		if r.Tree {
			lead += "└ "
		}
		fold := ""
		if r.Fold != "" {
			fold = r.Fold + " "
		}
		room := max(1, width-1-ansi.StringWidth(lead)-1)
		name := r.Name
		if ansi.StringWidth(fold+name) > room { // "none need you" is the first thing to give up
			name = strings.TrimSuffix(name, " · none need you")
		}
		text := MiddleCut(fold+name, room)
		return pad(on(ThemeDim).Render(lead + text))
	case OneAgent:
		// drawn below
	}
	// An agent row.
	lead := ""
	if r.Depth > 0 {
		corner := "└ "
		if r.Mid {
			corner = "├ "
		}
		lead = on(ThemeDim).Render(strings.Repeat("  ", r.Depth) + corner)
	}
	lw := r.letterWidth()
	letter, letterColor := OneLine(r.Letter), ThemeAccent
	letter += strings.Repeat(" ", max(0, lw-ansi.StringWidth(letter))) // a one-letter label (or none) in a two-letter column
	dot, dotColor := dotFor(r.Class, r.State)
	if r.Ended {
		dot = "·"
	}
	stateColor := ThemeDim
	switch r.Class {
	case OneNeedsYou:
		stateColor = ThemeNeeds
	case OneWorking:
		stateColor = ThemeWorking
	case OneIdle:
		// dim, as set above
	}
	if r.Warn {
		stateColor = ThemeNeeds
	}
	nameColor := ThemeText
	if r.Faint {
		dotColor, stateColor, nameColor = ThemeDim, ThemeDim, ThemeDim
	}
	right := OneLine(r.State)
	rightColor := stateColor
	if r.Where != "" {
		right = MiddleCut(r.Where, max(4, width/3))
		rightColor = ThemeDim
	}
	fixed := 1 + ansi.StringWidth(ansi.Strip(lead)) + lw + 3 // margin, nesting, then letter, space, dot, space
	nameRoom := width - fixed - ansi.StringWidth(right) - 2  // one column gap before the right-hand word, one of padding after
	long := (r.KeepState || r.Ended) && r.Where == ""
	foldW := 0
	fold := ""
	if r.Fold != "" { // an agent with branches under it
		fold = r.Fold + " "
		foldW = ansi.StringWidth(fold)
	}
	foldW += ansi.StringWidth(r.Swap)
	tag, tagW := OneLine(r.Tag), 0
	if tag != "" {
		tagW = 1 + ansi.StringWidth(tag)
		beside := width - fixed - foldW - tagW - 1
		if r.Where == "" {
			word := right
			if first, _, timed := strings.Cut(right, " "); long && r.Warn && timed {
				word = first
			}
			beside -= 1 + ansi.StringWidth(word)
		}
		if beside < 1 {
			tag, tagW = "", 0
		}
		nameRoom -= tagW
	}
	if nameRoom < 6 && !long && (tag == "" || r.Where != "") { // too narrow for the right-hand word: the name matters more
		right, nameRoom = "", width-fixed-1-tagW
	}
	nameRoom -= foldW
	// The context size goes just before the right-hand word, and is the first
	// thing cut: it stays only while the whole name still fits beside it.
	ctxText := ""
	takeContext := func() {
		if r.Context != "" && right != "" {
			withCtx := nameRoom - ansi.StringWidth(r.Context) - 1
			if withCtx >= ansi.StringWidth(OneLine(r.Name)) {
				ctxText, nameRoom = r.Context, withCtx
			}
		}
	}
	gate := 0
	if long {
		gate = width - fixed - shortStateWidth - 2
		if gate < 6 {
			gate = width - fixed - 1
		}
		gate -= foldW + tagW
	} else {
		takeContext()
		gate = nameRoom
	}
	take := func(cols int) {
		gate -= cols
		nameRoom -= cols
	}
	mark := ""
	if sign, tone := positionMark(r.Lead, r.Specialist); sign != "" && gate >= 8 {
		take(2)
		mark = space + on(tone).Render(sign)
	}
	if r.Held && gate >= 8 {
		take(2)
		tone := ThemeAccent
		if r.HeldDraft || r.Faint {
			tone = ThemeDim
		}
		mark += space + on(tone).Render(HeldMark)
	}
	if r.OldMCP && gate >= 8 {
		take(2)
		mark += space + on(ThemeDim).Render(OldMCPMark)
	}
	if word := OneLine(r.Mark); word != "" {
		// The word gets what the whole name leaves: in full, cut with "…", or
		// (with fewer than four columns left) not at all.
		spare := nameRoom - ansi.StringWidth(OneLine(r.Name)) - 1
		if spare >= 4 {
			word = ansi.Truncate(word, spare, "…")
			take(ansi.StringWidth(word) + 1)
			mark = space + on(ThemeDim).Render(word) + mark
		}
	}
	sign := r.Program.Sign()
	if gate < 8 {
		sign = ""
	}
	if sign != "" {
		take(1 + ansi.StringWidth(sign))
	}
	if long {
		floor := min(6, ansi.StringWidth(OneLine(r.Name)))
		if first, _, timed := strings.Cut(right, " "); r.Warn && timed && nameRoom < floor {
			nameRoom += ansi.StringWidth(right) - ansi.StringWidth(first)
			right = first
		}
		takeContext()
	}
	if sign != "" {
		tone, nickTone := ProgramColour(r.Program.ID), ThemeDim
		if r.Faint {
			tone = ThemeDim
		}
		badge := space + on(tone).Render(sign)
		if nick := OneLine(r.Program.Nick); nick != "" {
			if nameRoom-1-ansi.StringWidth(nick) >= ansi.StringWidth(OneLine(r.Name)) {
				badge += space + on(nickTone).Render(nick)
				nameRoom -= 1 + ansi.StringWidth(nick)
			}
		}
		mark += badge
	}
	if tag != "" {
		tone := ThemeKilled
		if r.Faint {
			tone = ThemeDim
		}
		mark = space + on(tone).Render(tag) + mark
	}
	name := SegmentCut(r.Name, max(1, nameRoom))
	swap := ""
	if r.Swap != "" {
		swap = on(ThemeAccent).Render(r.Swap)
	}
	text := lead + on(letterColor).Render(letter) + space + on(dotColor).Render(dot) + space + swap + on(ThemeDim).Render(fold) + on(nameColor).Render(name) + mark
	if right != "" {
		tail := on(rightColor).Render(right)
		tailW := ansi.StringWidth(right)
		if ctxText != "" {
			tone := r.ContextTone
			if tone == "" {
				tone = ThemeDim
			}
			tail = on(tone).Render(ctxText) + space + tail
			tailW += ansi.StringWidth(ctxText) + 1
		}
		gap := width - 1 - ansi.StringWidth(ansi.Strip(text)) - tailW - 1
		if gap < 1 {
			gap = 1
		}
		text += on(ThemeText).Render(strings.Repeat(" ", gap)) + tail
	}
	return pad(text)
}

// LeadMark is the small mark after the name of a project's lead.
const LeadMark = "◆"

const SpecialistMark = "◇"

func positionMark(lead, specialist bool) (string, lipgloss.Color) {
	switch {
	case lead:
		return LeadMark, ThemeAccent
	case specialist:
		return SpecialistMark, FadeColour(ThemeAccent, 1)
	}
	return "", ThemeDim
}

func PositionLegend() string {
	lead, leadTone := positionMark(true, false)
	specialist, tone := positionMark(false, true)
	return ThemeOn(leadTone).Render(lead) + ThemeOn(ThemeDim).Render(" lead  ") + ThemeOn(tone).Render(specialist) + ThemeOn(ThemeDim).Render(" specialist")
}

const shortStateWidth = 4

// HeldMark is the mark after the name of an agent with a held message.
const HeldMark = "✎"

// OldMCPMark is the dim mark after the name of an agent that keeps an old
// list of MCP servers until it is restarted.
const OldMCPMark = "↻"

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// renderOneUnder is the selected row's one-line summary: its last message, cut
// to fit, dim, under the row (mockup: indented under the name).
func renderOneUnder(text string, shift, width int) string {
	indent := 5 + shift // shift: the project level's indent (LevelIndent)
	room := max(1, width-indent-1)
	text = "“" + strings.TrimSpace(OneLine(text)) + "”"
	text = ansi.Truncate(text, room, "…")
	return ThemePad(ThemeOn(ThemeDim).Render(strings.Repeat(" ", indent)+text), width, "")
}

func renderOneLost(r OneRow, width int) string {
	indent := 4 + r.letterWidth() + 2*min(r.Depth, 3) + LevelIndent(r.Level, width)
	for _, left := range []int{indent, 2} {
		for _, words := range r.Lost[:len(r.Lost)-1] {
			if text := OneLine(words); left+ansi.StringWidth(text) < width {
				return ThemePad(ThemeOn(ThemeDim).Render(strings.Repeat(" ", left)+text), width, "")
			}
		}
	}
	text := ansi.Truncate(OneLine(r.Lost[len(r.Lost)-1]), max(1, width-indent-1), "…")
	return ThemePad(ThemeOn(ThemeDim).Render(strings.Repeat(" ", indent)+text), width, "")
}

// renderOneCatch is an agent's catch-up line: dim, under its row, indented past
// the letter and dot, cut to the width with the age kept at the end. It never wraps.
func renderOneCatch(r OneRow, width int) string {
	indent := 4 + r.letterWidth() + 2*min(r.Depth, 3) + LevelIndent(r.Level, width)
	room := max(1, width-indent-1)
	tail := ""
	if r.CatchAge != "" {
		tail = " · " + r.CatchAge
		if ansi.StringWidth(tail) >= room {
			tail = ""
		}
	}
	text := ansi.Truncate(strings.TrimSpace(OneLine(r.Catch)), room-ansi.StringWidth(tail), "…")
	return ThemePad(ThemeOn(ThemeDim).Render(strings.Repeat(" ", indent)+text+tail), width, "")
}

// OneWelcome is what the right pane says before anything has been opened: the
// three keys that matter. The keys are checked by the every-key test.
var OneWelcome = []HelpKey{
	{Keys: "↵", Does: "open the agent under the cursor"},
	{Keys: "W", Does: "jump to the next agent that needs you"},
	{Keys: "c", Does: "start a new agent"},
}

// OneWelcomeKeys is the welcome's keys where they are shown. The inbox has no
// row to start an agent in, so c does nothing there and is not named.
func OneWelcomeKeys(inbox bool) []HelpKey {
	if !inbox {
		return OneWelcome
	}
	var keys []HelpKey
	for _, k := range OneWelcome {
		if k.Keys != "c" {
			keys = append(keys, k)
		}
	}
	return keys
}

// RenderOneWelcome draws the right pane's inside while nothing is shown.
func RenderOneWelcome(width, height int, inbox bool) []string {
	var lines []string
	add := func(text string) { lines = append(lines, ThemePad(ThemeOn(ThemeText).Render(" "+text), width, "")) }
	blank := func() { lines = append(lines, ThemePad("", width, "")) }
	blank()
	add("Nothing open yet.")
	blank()
	for _, k := range OneWelcomeKeys(inbox) {
		keyCell := ThemeOn(ThemeAccent).Render(" " + k.Keys + strings.Repeat(" ", max(1, 4-ansi.StringWidth(k.Keys))))
		for i, part := range WrapText(k.Does, max(1, width-5)) {
			cell := ThemeOn(ThemeDim).Render(strings.Repeat(" ", 5))
			if i == 0 {
				cell = keyCell
			}
			lines = append(lines, ThemePad(ansi.Truncate(cell+ThemeOn(ThemeDim).Render(part), width, "…"), width, ""))
		}
	}
	blank()
	for _, part := range WrapText("The agent opens here, in its own terminal.", max(1, width-1)) {
		part = " " + part
		lines = append(lines, ThemePad(ansi.Truncate(ThemeOn(ThemeDim).Render(part), width, "…"), width, ""))
	}
	if ansi.StringWidth(" New here? ~ opens Home, with a guide.") <= width {
		lines = append(lines, ThemePad(ansi.Truncate(ThemeOn(ThemeDim).Render(" New here? ")+ThemeOn(ThemeAccent).Render("~")+ThemeOn(ThemeDim).Render(" opens Home, with a guide."), width, "…"), width, ""))
	} else {
		for _, part := range WrapText("New here? ~ opens Home, with a guide.", max(1, width-1)) {
			part = " " + part
			styled := strings.Replace(ThemeOn(ThemeDim).Render(part), "~", ThemeOn(ThemeAccent).Render("~")+ThemeOn(ThemeDim).Render(""), 1)
			lines = append(lines, ThemePad(ansi.Truncate(styled, width, "…"), width, ""))
		}
	}
	for len(lines) < height {
		blank()
	}
	return lines[:min(len(lines), height)]
}

// styleTitle draws a box title dim, with the word "arbor" in the accent colour
// (the mockup's header), and the inbox count ("inbox 3") at its end in the
// needs-you colour while it is more than 0 (dim at 0).
func styleTitle(text string) string {
	dim := ThemeOn(ThemeDim)
	tail := ""
	if m := inboxCountRe.FindStringSubmatch(text); m != nil && m[1] != "0" {
		text = strings.TrimSuffix(text, m[0])
		tail = dim.Render(" · ") + ThemeOn(ThemeNeeds).Render("inbox "+m[1]) + dim.Render(" ")
	}
	if rest, ok := strings.CutPrefix(text, " arbor"); ok {
		return dim.Render(" ") + ThemeOn(ThemeAccent).Render("arbor") + dim.Render(rest) + tail
	}
	return dim.Render(text) + tail
}

// inboxCountRe finds the inbox count at the end of a title (" · inbox 3 ",
// the padded form the box draws).
var inboxCountRe = regexp.MustCompile(` · inbox ([0-9]+) $`)

// listBoxTop chooses what the list box's top border says: its title and, when
// there is a usage figure, the longest form of it that fits beside the title.
// The figure matters more than the title, so a narrow box drops the title's
// detail first, then the title.
func listBoxTop(s OneScreen, listOuter int) (title, figure string) {
	inner := listOuter - 2
	title = s.Title
	if ansi.StringWidth(title)+4 > inner && s.ShortTitle != "" {
		title = s.ShortTitle
	}
	if ansi.StringWidth(title)+4 > inner && s.TinyTitle != "" {
		title = s.TinyTitle
	}
	for _, f := range s.Usage {
		titles := []string{title, s.ShortTitle, "arbor", ""}
		if s.TinyTitle != "" { // the inbox count stays: the figure gets shorter first
			titles = []string{title, s.ShortTitle, s.TinyTitle}
		}
		for _, t := range titles {
			used := ansi.StringWidth(f) + 3 // a space each side, and a dash before the corner
			if t != "" {
				used += ansi.StringWidth(t) + 2
			}
			if used <= inner {
				return t, f
			}
		}
	}
	return title, ""
}

// OneScreen is everything the whole screen needs.
type OneScreen struct {
	Rows []OneRow
	// Title is the list box's title ("arbor · 4 projects · 7 agents · inbox
	// 2"); ShortTitle is used when the box is too narrow for it, and TinyTitle
	// ("arbor · inbox 2") when even that does not fit, so the inbox count
	// stays in sight.
	Title, ShortTitle, TinyTitle string
	// ListWidth is the list box's outer width; 0 makes it fill the whole width
	// (an agent is shown beside Arbor, so Arbor's pane is only the list).
	ListWidth     int
	Width, Height int    // the whole terminal
	Bottom        string // the finished bottom line (one row, or up to three for a long question or notice)
	// Float is how many of the first rows of Bottom are drawn over the bottom
	// of the list instead of taking rows from it, so a long message never
	// changes the list's height.
	Float int
	// Inbox is true while the inbox fills the list's place: the welcome then
	// names only the keys that work there.
	Inbox bool
	// Panel, when not nil, draws what an action opened (a reply box, a fold
	// summary with its y/n, a diff, numbered options ...). It is given the
	// inner size and returns the text. A panel takes Arbor's whole pane while an
	// agent is shown beside Arbor (the list is hidden behind it), and the
	// welcome's place otherwise. The app is told when it was drawn (PanelDrawn).
	Panel      func(width, height int) string
	PanelTitle string
	PanelDrawn *bool // set to true when Panel was called
	// PanelWide makes the panel take the whole width even when the list is
	// beside it: the overlays that are two panes themselves (Settings,
	// Identities) need the room.
	PanelWide bool
	// HideSummaries is passed on to the list (see OneList).
	HideSummaries bool
	ListTop       *int
	ListPlace     string
	// Usage is the usage figure's forms, longest first ("Claude wk 42% · Codex
	// 5h 3%", then shorter); the list's top border shows the first that fits.
	// UsageWarn colours it as a warning. Empty: no figure.
	Usage     []string
	UsageWarn bool
	// Detail, when not nil, takes the welcome's place in the right pane (an
	// agent's catch-up). A Panel still wins over it.
	Detail *OneDetail
	// Brief, when not nil, takes the welcome's place the same way while the
	// cursor is on a project heading. Detail and Panel win over it.
	Brief *OneBrief
	// Waiting, when not empty, is the question the cursor's agent waits on
	// (what it is about and its numbered options), under the title
	// WaitingTitle. It takes the welcome's place and wins over Detail: the
	// owner sees what A and a digit would answer. A Panel still wins over it.
	// It is given the inner size (less a margin column), the size the panel
	// after A gets; a blank line goes above it when there is room for one.
	Waiting      func(width, height int) []string
	WaitingTitle string
}

// panelLines turns a panel's text into exactly height lines of width columns.
func panelLines(text string, width, height int) []string {
	var lines []string
	for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		lines = append(lines, ThemePad(ansi.Truncate(l, width, "…"), width, ""))
		if len(lines) == height {
			break
		}
	}
	for len(lines) < height {
		lines = append(lines, ThemePad("", width, ""))
	}
	return lines
}

// RenderOneScreen draws the list, the right pane's welcome (when the list does
// not fill the width) and the bottom line.
func RenderOneScreen(s OneScreen) string {
	floated, paneH, listOuter := oneScreenSizes(s)
	title, figure := listBoxTop(s, listOuter)
	var body string
	switch {
	case oneScreenListHidden(s, listOuter):
		// an agent is shown: the panel takes Arbor's whole pane, the list is hidden
		inner := max(1, s.Width-2)
		body = ThemeBox(panelLines(s.Panel(inner, paneH), inner, paneH), inner, s.PanelTitle, false)
		if s.PanelDrawn != nil {
			*s.PanelDrawn = true
		}
	default:
		listLines := RenderOneList(oneScreenList(s, floated, paneH, listOuter))
		for len(listLines) < paneH {
			listLines = append(listLines, ThemePad("", max(1, listOuter-2), ""))
		}
		list := ThemeBoxFigure(listLines, max(1, listOuter-2), title, figure, s.UsageWarn, false)
		body = list
		if listOuter < s.Width {
			rightInner := max(1, s.Width-listOuter-2)
			right := ThemeBox(RenderOneWelcome(rightInner, paneH, s.Inbox), rightInner, "welcome", false)
			if s.Brief != nil {
				right = ThemeBox(RenderOneBrief(*s.Brief, rightInner, paneH), rightInner, OneBriefTitle(*s.Brief), false)
			}
			if s.Detail != nil {
				right = ThemeBox(RenderOneDetail(*s.Detail, rightInner, paneH), rightInner, "catch-up", false)
			}
			if s.Waiting != nil {
				if w := s.Waiting(max(1, rightInner-1), paneH); len(w) > 0 {
					if len(w) < paneH {
						w = append([]string{""}, w...)
					}
					text := " " + strings.Join(w, "\n ")
					right = ThemeBox(panelLines(text, rightInner, paneH), rightInner, s.WaitingTitle, false)
				}
			}
			if s.Panel != nil { // nothing shown: the panel takes the welcome's place
				right = ThemeBox(panelLines(s.Panel(rightInner, paneH), rightInner, paneH), rightInner, s.PanelTitle, false)
				if s.PanelDrawn != nil {
					*s.PanelDrawn = true
				}
			}
			body = lipgloss.JoinHorizontal(lipgloss.Top, list, right)
		}
	}
	if floated > 0 {
		rows := strings.Split(body, "\n")
		over := strings.Split(s.Bottom, "\n")[:floated]
		for i, r := range over {
			if at := len(rows) - floated + i; at >= 0 {
				rows[at] = ThemePad(ansi.Truncate(r, s.Width, "…"), s.Width, "")
			}
		}
		body = strings.Join(rows, "\n")
	}
	footer := strings.Join(strings.Split(s.Bottom, "\n")[floated:], "\n")
	return clampView(body+"\n"+footer, s.Width, s.Height)
}

func oneScreenSizes(s OneScreen) (floated, paneH, listOuter int) {
	floated = min(max(0, s.Float), strings.Count(s.Bottom, "\n"))
	paneH = max(1, s.Height-(strings.Count(s.Bottom, "\n")-floated)-1-2)
	listOuter = s.ListWidth
	if listOuter <= 0 || listOuter >= s.Width {
		listOuter = s.Width
	}
	return floated, paneH, listOuter
}

func oneScreenListHidden(s OneScreen, listOuter int) bool {
	return s.Panel != nil && (listOuter >= s.Width || s.PanelWide)
}

func oneScreenList(s OneScreen, floated, paneH, listOuter int) OneList {
	listH := max(1, paneH-max(0, floated-1))
	return OneList{Rows: s.Rows, Width: max(1, listOuter-2), Height: listH, HideSummaries: s.HideSummaries, Top: s.ListTop, Place: s.ListPlace}
}

func OneScreenRowAt(s OneScreen, x, y int) int {
	floated, paneH, listOuter := oneScreenSizes(s)
	if oneScreenListHidden(s, listOuter) || x < 1 || x > listOuter-2 {
		return -1
	}
	return OneListRowAt(oneScreenList(s, floated, paneH, listOuter), y-1)
}
