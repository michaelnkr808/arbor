package ui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// This file draws the Agents view: the list on the left and, on the
// right, the details of a Claude Code session. The app package decides what
// goes in the rows and the details; these functions only lay it out.

// AgentRow is one line of the Agents list: either a group heading (a
// project's name) or something you can select.
type AgentRow struct {
	Header bool   // a heading (a project's, or a note under one)
	Name   string // the heading text, or the agent's name
	// Indent is drawn before the name of a nested row ("  ↳ " for a lead's
	// worker). It is kept apart from Name because Name is cleaned to one
	// line, which strips leading spaces.
	Indent string
	// Fold is the marker before a project heading's name: "▼" when its agents
	// are shown, "▸" when they are folded away, "" for a note. Summary is the
	// faint-or-amber text after it ("3 agents · needs you"); Warn makes it amber.
	Fold    string
	Summary string
	// ShortSummary is the form used when the full one would cut the name.
	// ShortName is a shorter form of a heading's name (a machine's), used
	// when even the short summary would not fit beside the name.
	ShortSummary string
	ShortName    string
	Title        string // the Claude Code session title, shown after the name; may be empty
	State        string // the state in words ("working", "needs you"); empty for a heading
	Age          string // how long it has been running, such as "5m"; may be empty
	Tag          string // a short red tag after the name, such as "skip"; may be empty
	Mark         string // a short faint word after the name, such as "outside" (an agent Arbor did not start); may be empty
	Warn         bool   // draw the state in amber (the agent needs you)
	Dim          bool   // draw the whole row faint (a terminal session you can't act on)
	// Runtime is the program behind the agent: "claude", "codex" or empty
	// (an Arbor node). "codex" is drawn faintly after the name; "claude" is
	// the usual case and is not drawn.
	Runtime string
	// Context is the agent's context size ("38k" or "6%"), drawn faintly after
	// the age. Compacted says it is the size right after a /compact, and Cold
	// that the agent's prompt cache has probably gone cold; each is drawn as a
	// faint word after the figure. All are empty when it can't be read.
	Context   string
	Compacted bool
	Cold      bool
	// Asked marks an idle agent whose last message ended in a question. It is
	// a guess from the transcript or the program's own file, or for Grok Build,
	// Antigravity and Muse Code from the last answer on its screen, so its State reads "asked?".
	Asked bool
	// Label is the agent letter drawn in front of the row: the key that
	// shows this agent beside Arbor. Empty on a row that has none.
	Label string
}

// PickerChoice is one line of the "start an agent" picker.
type PickerChoice struct {
	Name   string // such as "Lead" or "Claude Code (plain)"
	Detail string // a short faint note, such as the prompt file
	Skip   bool   // the role starts the agent without permission prompts
	// Warn is the part of Name drawn in the warning colour ("skip perms" or
	// "skip"), "" for none.
	Warn string
	// Dim draws the whole name faint: a line that can't be picked (an identity
	// that would be refused).
	Dim bool
	// Lead is drawn before the name: "▶ Start" or "▶" on the lines that start
	// something, in the accent colour; blank spaces on a setting line so its
	// name lines up. Enter is this line's hint for Enter ("↵ start"), "" for
	// the plain "↵ choose". Gap puts a blank row before the line, to set the
	// setting lines apart from the lines that start something.
	Lead, Enter string
	Gap         bool
	// Tail is text the owner typed, drawn in the normal colour after the
	// dim Detail (the Command line's extra flags). Pre is typed text drawn
	// before the Detail (the Command line's environment settings, which come
	// before "claude").
	Tail, Pre string
}

// PickerMenu is a small pop-up window drawn on top of the picker: the list of
// identities, models or efforts to choose from (see agentsview/agents_menu.go).
type PickerMenu struct {
	Title   string
	Choices []PickerChoice
	Cursor  int
	// Typing is true while the pop-up asks for text instead of showing its
	// list ("other..." in the model list): Prompt is the question and Input
	// the text box, already drawn.
	Typing        bool
	Prompt, Input string
	// Note is one line in the warning colour under the list or the question:
	// why a line can't be picked or why the typed text was refused.
	Note string
	// Fold is the hint for the fold keys ("space open/close") when some line
	// has lines folded under it; "" otherwise.
	Fold string
}

// AgentPicker is everything the picker overlay needs.
type AgentPicker struct {
	Choices []PickerChoice
	Cursor  int
	Folder  string // where the agent will start
	Project string // the project it starts in, such as "Notes"; may be empty
	// Title and Subtitle replace "Start an agent" and the "Start in" line
	// when set (the picker that files an agent under a project).
	Title, Subtitle string
	// Perms is true when Tab switches the Permissions line (the start picker);
	// the hint line then says so.
	Perms       bool
	PermsSwitch string
	// Menu is the pop-up on top of the picker, nil when none is open.
	Menu *PickerMenu
	// Note is a reason drawn whole (wrapped) in the warning colour under the
	// list, such as why the Command line's flags would be refused.
	Note    string
	Warning string
}

// maxPickerWidth keeps the box readable on wide terminals.
const maxPickerWidth = 80

// RenderAgentPicker draws the picker centered in a width x height window, the
// same way the other pop-ups are drawn.
func RenderAgentPicker(p AgentPicker, width, height int) string {
	contentW := max(1, min(maxPickerWidth, width-6))
	innerW := popupInner(contentW)
	room := max(1, height-8)
	where := "in " + OneLine(p.Folder)
	if p.Project != "" {
		where = "Start in: " + OneLine(p.Project) + "  " + OneLine(p.Folder)
	}
	title := "Start an agent"
	if p.Title != "" {
		title, where = OneLine(p.Title), OneLine(p.Subtitle)
	}
	wrapW := max(1, innerW-popupSide)
	var noteL, warnL []string
	if p.Note != "" {
		noteL = WrapText(OneLine(p.Note), wrapW)
	}
	if p.Warning != "" {
		warnL = WrapText(OneLine(p.Warning), wrapW)
	}
	showWhere, hintGap := true, true
	if p.Warning != "" {
		inner := height - 2
		fixed := func() int {
			n := 1 + len(warnL) + 1
			if hintGap {
				n++
			}
			if showWhere {
				n += 2
			}
			if len(noteL) > 0 {
				n += 1 + len(noteL)
			}
			return n
		}
		room = min(room, inner-fixed())
		if room < 1 {
			showWhere = false
			room = inner - fixed()
		}
		if room < 1 {
			hintGap = false
			room = inner - fixed()
		}
		for room < 1 && len(noteL) > 0 {
			noteL = noteL[:len(noteL)-1]
			if len(noteL) > 0 {
				noteL[len(noteL)-1] = strings.TrimRight(noteL[len(noteL)-1], " ") + "…"
			}
			room = inner - fixed()
		}
		room = max(1, room)
	}
	var lines []string
	if showWhere {
		lines = append(lines, popLine(ThemeOn(ThemeDim).Render(where), innerW), popLine("", innerW))
	}
	start := 0
	if p.Cursor >= room {
		start = p.Cursor - room + 1
	}
	used := 0
	for i := start; i < len(p.Choices) && used < room; i++ {
		if p.Choices[i].Gap && i > start && used+2 > room {
			break
		}
		if p.Choices[i].Gap && i > start {
			lines = append(lines, popLine("", innerW))
			used++
		}
		lines = append(lines, pickerLine(p.Choices[i], i == p.Cursor, innerW))
		used++
	}
	enter := "↵ choose"
	if p.Cursor >= 0 && p.Cursor < len(p.Choices) && p.Choices[p.Cursor].Enter != "" {
		enter = p.Choices[p.Cursor].Enter
	}
	// Esc comes first so a narrow window never drops it.
	hint := Hints("Esc close", enter, "j/k move")
	if p.Perms && !strings.HasPrefix(enter, "↵/Tab") {
		hint = append(hint, NewHint("Tab "+p.PermsSwitch+" permissions"))
	}
	for _, block := range [][]string{noteL, warnL} {
		if len(block) == 0 {
			continue
		}
		lines = append(lines, popLine("", innerW))
		for _, l := range block {
			lines = append(lines, popLine(ThemeOn(ThemeNeeds).Render(l), innerW))
		}
	}
	if hintGap {
		lines = append(lines, popLine("", innerW))
	}
	lines = append(lines, ThemeHint(innerW, hint))
	base := popupPlace(title, lines, innerW, width, height)
	if p.Menu != nil {
		return overlayCentered(base, renderPickerMenu(*p.Menu, width, height), width, height)
	}
	return base
}

// OverlayPickerMenu draws the pop-up mn on top of base (a width x height
// block), the way the c picker draws its Model and Effort pop-ups. The
// Settings page uses it for the Identities editor's pick lists.
func OverlayPickerMenu(base string, mn PickerMenu, width, height int) string {
	rows := strings.Split(base, "\n")
	for len(rows) < height { // a short pane: the box still centres in the full height
		rows = append(rows, "")
	}
	for i, r := range rows { // a short row: pad it so the box lands in the right columns
		if w := ansi.StringWidth(r); w < width {
			rows[i] = r + strings.Repeat(" ", width-w)
		}
	}
	return overlayCentered(strings.Join(rows, "\n"), renderPickerMenu(mn, width, height), width, height)
}

// renderPickerMenu draws the pop-up that sits on top of the picker: a themed
// box with its title in the top border, the list (or the question), a note in
// the warning colour when there is one, and a hint line.
func renderPickerMenu(mn PickerMenu, width, height int) string {
	contentW := 32 // wide enough for the hint line
	for _, c := range mn.Choices {
		w := len(leadingSpaces(c.Name)) + ansi.StringWidth(OneLine(c.Name)) + 2
		if c.Detail != "" {
			w += 3 + ansi.StringWidth(OneLine(c.Detail))
		}
		contentW = max(contentW, w)
	}
	if mn.Typing {
		contentW = max(contentW, 56) // room for the question and a reason
	}
	contentW = max(1, min(contentW, min(64, width-10)))
	innerW := popupInner(contentW)
	var lines []string
	if mn.Typing {
		for _, l := range WrapText(OneLine(mn.Prompt), max(1, innerW-popupSide)) {
			lines = append(lines, popLine(ThemeOn(ThemeDim).Render(l), innerW))
		}
		lines = append(lines, popLine(mn.Input, innerW))
	} else {
		room := max(1, height-12)
		start := 0
		if mn.Cursor >= room {
			start = mn.Cursor - room + 1
		}
		for i := start; i < len(mn.Choices) && i-start < room; i++ {
			lines = append(lines, pickerLine(mn.Choices[i], i == mn.Cursor, innerW))
		}
	}
	if mn.Note != "" {
		lines = append(lines, popLine("", innerW)) // the whole reason: it wraps, never cut
		for _, l := range WrapText(OneLine(mn.Note), max(1, innerW-popupSide)) {
			lines = append(lines, popLine(ThemeOn(ThemeNeeds).Render(l), innerW))
		}
	}
	hint := Hints("↵ choose", "j/k move", "Esc back")
	if mn.Fold != "" {
		hint = Hints("↵ choose", "j/k move", mn.Fold, "Esc back")
	}
	if mn.Typing {
		hint = Hints("↵ use it", "Esc back")
	}
	lines = append(lines, popLine("", innerW), ThemeHint(innerW, hint))
	return ThemeBox(lines, innerW, mn.Title, true)
}

// overlayCentered draws box (a block of lines) on top of base, centred in a
// width x height window: each row of the box replaces the middle of the row of
// base under it, and the rest of that row stays as it was.
func overlayCentered(base, box string, width, height int) string {
	rows := strings.Split(base, "\n")
	boxRows := strings.Split(box, "\n")
	boxW := 0
	for _, r := range boxRows {
		boxW = max(boxW, ansi.StringWidth(r))
	}
	left := max(0, (width-boxW)/2)
	top := max(0, (height-len(boxRows))/2)
	for i, r := range boxRows {
		y := top + i
		if y >= len(rows) {
			break
		}
		rows[y] = ansi.Cut(rows[y], 0, left) + r + ansi.Cut(rows[y], left+boxW, width)
	}
	return strings.Join(rows, "\n")
}

// pickerLine is "name [skip]   detail". The name is in the normal colour, the
// red tag marks a role that skips permission prompts, Warn is the
// part of the name drawn in the warning colour (the picker's own Permissions
// setting), and the detail is drawn dim after a clear gap, on the selected row
// too, so the name and its note never run together.
func pickerLine(c PickerChoice, selected bool, innerW int) string {
	name := OneLine(c.Name)
	var spans []popSpan
	if c.Lead != "" {
		color := ThemeText
		if strings.TrimSpace(c.Lead) != "" {
			color = ThemeAccent
		}
		spans = append(spans, popSpan{c.Lead, color}, popSpan{" ", ThemeText})
	}
	// OneLine trims the spaces in front of a name, which moved rows with no
	// fold mark one column left of the rows with one. Put those spaces back.
	if pad := leadingSpaces(c.Name); pad != "" {
		spans = append(spans, popSpan{pad, ThemeText})
	}
	if c.Dim {
		spans = append(spans, popSpan{name, ThemeDim})
	} else if before, after, found := strings.Cut(name, c.Warn); c.Warn != "" && found {
		spans = append(spans, popSpan{before, ThemeText}, popSpan{c.Warn, ThemeNeeds}, popSpan{after, ThemeText})
	} else {
		spans = append(spans, popSpan{name, ThemeText})
	}
	if c.Skip {
		spans = append(spans, popSpan{" ", ThemeText}, popSpan{"[skip]", ThemeKilled})
	}
	if c.Pre != "" {
		spans = append(spans, popSpan{"   ", ThemeText}, popSpan{OneLine(c.Pre), ThemeText})
	}
	if c.Detail != "" {
		gap := "   "
		if c.Pre != "" {
			gap = " "
		}
		spans = append(spans, popSpan{gap, ThemeText}, popSpan{OneLine(c.Detail), ThemeDim})
	}
	if c.Tail != "" {
		spans = append(spans, popSpan{" ", ThemeText}, popSpan{OneLine(c.Tail), ThemeText})
	}
	return popRow(innerW, selected, spans...)
}

// leadingSpaces is the run of plain spaces at the start of s.
func leadingSpaces(s string) string {
	return s[:len(s)-len(strings.TrimLeft(s, " "))]
}

// ClaudeDetail is what the right pane shows for a Claude Code session.
type ClaudeDetail struct {
	Name     string
	Project  string // the project it belongs to, or "Other"
	State    string // in words
	Reason   string // why it needs you; only set for sessions Arbor started
	Started  string // "5 minutes ago"
	Worktree string // the session's worktree folder, may be empty
	// ExtraFlags are the owner's extra flags the agent was started with, "" for none.
	ExtraFlags string
	Title      string // the Claude Code session title, may be empty
	// Loading is true while the diff pane's first read is out.
	Loading bool

	// Slim draws the agent preview in three parts: one header line
	// (name, project, state, how long in it), the agent's last message, and
	// one hint line. Since is the time in the state ("4m"); Last is the last
	// message read from the conversation (never the screen), "" when it could
	// not be read, and then no body is drawn.
	Slim  bool
	Since string
	Last  string

	ActionNote string // the last stop or remove result for this session
	Hint       string // what the keys do, one line
	// Answer is the lines about answering the agent: its numbered options,
	// the reply box, or why it can't be answered. Drawn under the hint.
	Answer []string
	// AnswerOptions is how many of the last Answer lines are the options and
	// their heading (0 when Answer is not a list of options). They are kept
	// on screen before anything else when the pane is short.
	AnswerOptions int
	AnswerSubject int
	// AnswerKeys is the hint for answering ("A then 1-3"); the slim preview
	// puts it first on its hint line while a numbered prompt is up.
	AnswerKeys string
}

// RenderClaudeDetail draws the details as plain labelled lines.
func RenderClaudeDetail(d ClaudeDetail, width, height int) string {
	// When a question waits for an answer, it comes first: the less important
	// lines are dropped one by one, then each option is cut to one line, and
	// only then lines of the question (FitQuestion).
	drop := 0
	lines := wrapAll(detailHead(d, drop), width)
	for d.AnswerOptions > 0 && drop < detailDroppable && len(lines) > height {
		drop++
		lines = wrapAll(detailHead(d, drop), width)
	}
	if d.AnswerOptions > 0 && len(lines) > height {
		split := len(d.Answer) - d.AnswerOptions - 1
		question, tail := d.Answer[:split], d.Answer[split:]
		d.Answer = nil
		lines = append(wrapAll(detailHead(d, drop), width), "")
		lines = lines[:min(len(lines), max(0, height-d.AnswerOptions))]
		fitted, _ := FitQuestion(question, tail, d.AnswerSubject, width, height-len(lines))
		lines = append(lines, fitted...)
	}
	if d.Slim {
		return clipLines(slimTail(d, lines, width, height), height)
	}
	return clipLines(lines, height)
}

// FitQuestion fits a question and its tail (a blank line, a heading and one
// line for each option) in height rows. When they are too tall each option is
// cut to one line first, then lines of the question are left out: the first
// ones and the last one stay longest, and one line says how many are hidden.
// The last subject lines of the question are shown whole or not at all, and
// shown is false when they are not.
func FitQuestion(question, tail []string, subject, width, height int) (lines []string, shown bool) {
	width, height = max(1, width), max(1, height)
	start, options := wrapAll(question, width), wrapAll(tail, width)
	if len(start)+len(options) > height {
		options = nil
		for _, l := range tail {
			options = append(options, ansi.Truncate(l, width, "…"))
		}
	}
	if len(start)+len(options) <= height {
		return append(start, options...), true
	}
	room := height - len(options)
	options = options[min(len(options), 2, max(0, 1-room)):]
	if len(question) == 0 {
		return options[:min(len(options), height)], true
	}
	end := wrapAll(question[len(question)-min(len(question), max(1, subject)):], width)
	shown = subject == 0 || room > len(end)
	notice := "… what it asks about is hidden; Enter shows it"
	if !shown {
		start, end = nil, nil
	} else {
		if room <= len(end) {
			end = nil
		}
		start = start[:len(start)-len(end)]
		keep := max(0, room-1-len(end))
		notice = "… " + plural(len(start)-keep, "more line") + " hidden; make this pane taller, or Enter shows the agent"
		start = start[:keep]
	}
	lines = slices.Concat(start, []string{ansi.Truncate(notice, width, "…")}, end, options)
	return lines[:min(len(lines), height)], shown
}

// detailDroppable is how many optional lines detailHead can leave out.
const detailDroppable = 10

// detailHead is the labelled lines at the top of the details. drop leaves out
// that many of the optional lines, least important first.
func detailHead(d ClaudeDetail, drop int) []string {
	// keep says whether optional line number n (0 = first to go) stays.
	keep := func(n int) bool { return n >= drop }
	if d.Slim {
		return slimHead(d, drop)
	}
	head := []string{HeadingStyle.Render(OneLine(d.Name))}
	if keep(8) {
		head = append(head, "Project:  "+OneLine(d.Project))
	}
	head = append(head, "State:    "+OneLine(d.State))
	if d.Title != "" && keep(6) {
		head = append(head, "Title:    "+OneLine(d.Title))
	}
	if d.Reason != "" && keep(9) {
		head = append(head, "Waiting:  "+OneLine(d.Reason))
	}
	if d.Started != "" && keep(3) {
		head = append(head, "Started:  "+d.Started)
	}
	if d.Worktree != "" && keep(2) {
		head = append(head, "Worktree: "+OneLine(d.Worktree))
	}
	if d.ExtraFlags != "" && keep(1) {
		head = append(head, "Extra flags: "+OneLine(d.ExtraFlags))
	}
	if d.Hint != "" && keep(7) {
		head = append(head, DimStyle.Render(d.Hint))
	}
	if len(d.Answer) > 0 {
		head = append(head, "")
		head = append(head, d.Answer...)
	}
	if d.ActionNote != "" && keep(0) {
		head = append(head, "", OneLine(d.ActionNote))
	}
	return head
}

// slimHead is the top of the three-part preview: the header line, then only
// what the agent put there on purpose (the reason it waits) and the answer lines, which carry the options of a prompt.
func slimHead(d ClaudeDetail, drop int) []string {
	keep := func(n int) bool { return n >= drop }
	parts := []string{OneLine(d.Project), OneLine(d.State)}
	if d.Since != "" {
		parts[1] += " for " + OneLine(d.Since)
	}
	head := []string{HeadingStyle.Render(OneLine(d.Name)) + DimStyle.Render("  "+strings.Join(parts, " · "))}
	if d.Reason != "" && keep(9) {
		head = append(head, "Waiting: "+OneLine(d.Reason))
	}
	if d.ExtraFlags != "" && keep(1) {
		head = append(head, "Extra flags: "+OneLine(d.ExtraFlags))
	}
	if len(d.Answer) > 0 {
		head = append(head, "")
		head = append(head, d.Answer...)
	}
	if d.ActionNote != "" && keep(0) {
		head = append(head, "", OneLine(d.ActionNote))
	}
	return head
}

// slimTail adds the last message and the hint line under the head. The message
// fills what room is left (cut with an ellipsis when it is longer); with no
// message there is no body at all, and the hint follows the head directly.
func slimTail(d ClaudeDetail, lines []string, width, height int) []string {
	hint := wrapAll([]string{DimStyle.Render(OneLine(d.Hint))}, width)
	if d.Hint == "" {
		hint = nil
	}
	if strings.TrimSpace(d.Last) != "" {
		room := height - len(lines) - len(hint) - 2 // 2 = a blank line above the message and one above the hint
		if room >= 1 {
			var body []string
			for _, line := range strings.Split(SafeText(d.Last), "\n") {
				body = append(body, strings.Split(ansi.Wrap(strings.TrimRight(line, " "), max(1, width), ""), "\n")...)
			}
			if len(body) > room {
				body = body[:room]
				body[room-1] = ansi.Truncate(body[room-1]+" …", max(1, width), "…")
			}
			lines = append(lines, "")
			lines = append(lines, body...)
		}
	}
	if len(hint) > 0 {
		lines = append(lines, "")
		lines = append(lines, hint...)
	}
	return lines
}

// wrapAll wraps each line to the width.
func wrapAll(lines []string, width int) []string {
	var out []string
	for _, l := range lines {
		out = append(out, strings.Split(ansi.Wrap(l, max(1, width), ""), "\n")...)
	}
	return out
}

// clipLines keeps the first height lines.
func clipLines(lines []string, height int) string {
	if len(lines) > height {
		lines = lines[:max(1, height)]
	}
	return strings.Join(lines, "\n")
}
