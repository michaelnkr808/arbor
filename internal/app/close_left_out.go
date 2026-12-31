package app

import (
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const closeLeftReadOnHome = "Home (" + homeOpenKey + ") keeps this until you have read it there"

const (
	closeOnceSettled = "once that is settled, :close NAME"
	closeStartsNew   = "c starts a new agent"
	closeFinishKey   = "finish or cancel that key, then :close NAME again; if it says the same again, d ends it"
)

type closeLeft struct {
	name, why, todo string
}

func closeLeftOf(name, why string, unsent bool) closeLeft {
	l := closeLeft{name: name, why: closeWhyShort(why)}
	_, todo := closeRemedy(closeWhyInner(why))
	switch {
	case unsent:
		l.why, l.todo = "its box has unsent text", "send or clear it, then :close NAME"
	case strings.Contains(why, tmuxdesk.OpenCodeHalfKeyWhy):
		l.why, l.todo = tmuxdesk.OpenCodeHalfKeyWhy, closeFinishKey
	case strings.Contains(closeOutsideQuotes(why), ":close"):
		if l.why, l.todo, _ = strings.Cut(why, "; "); l.todo == "" || strings.HasPrefix(l.todo, "nothing was ") {
			l.why, l.todo = closeRemedy(why)
		}
	case strings.HasSuffix(why, "; "+closeStartsNew):
		l.todo = closeStartsNew
	case closeNeverSettles(why):
		l.why = why
	case todo != "":
		l.todo = todo
	case strings.Contains(l.why, "waiting for you"), strings.Contains(l.why, "waiting on a startup question"):
		l.todo = "answer it, then :close NAME"
	case strings.Contains(l.why, "working"):
		l.todo = ":close NAME once it is idle"
	default:
		l.todo = closeOnceSettled
	}
	return l
}

func closeNothingTyped(name, why string) string {
	todo := "try again when it is idle with an empty box"
	switch {
	case strings.Contains(why, tmuxdesk.OpenCodeHintWhy):
		return "Not closed: " + name + ": " + why + " " + tmuxdesk.OnlyDEnds
	case strings.Contains(why, tmuxdesk.OpenCodeHalfKeyWhy):
		todo = strings.ReplaceAll(closeFinishKey, "NAME", name)
	case strings.Contains(why, tmuxdesk.OpenCodeTooNarrow):
		todo += " in a wider pane"
	}
	return "Not closed: Arbor typed nothing into " + name + " (" + why + "); " + todo
}

var closeRemedies = strings.Fields("quit look continue send clear open answer rename give pick start try wait run end press show Enter if w :autopilot")

func closeStartsRemedy(s string) bool {
	word, _, ok := strings.Cut(s, " ")
	return ok && slices.ContainsFunc(closeRemedies, func(r string) bool { return strings.EqualFold(r, word) })
}

func closeOutsideQuotes(s string) string {
	out := []byte(s)
	for i := 0; i < len(s); i++ {
		if s[i] != '"' {
			continue
		}
		quoted, err := strconv.QuotedPrefix(s[i:])
		if err != nil {
			continue
		}
		for j := i + 1; j < i+len(quoted)-1; j++ {
			out[j] = 'x'
		}
		i += len(quoted) - 1
	}
	return string(out)
}

func closeRemedyAt(why string) (at int, said string) {
	plain := closeOutsideQuotes(why)
	if strings.HasPrefix(plain, "try again ") {
		said, _, _ = strings.Cut(plain, ": ")
		return 0, why[:len(said)]
	}
	for i := range plain {
		for _, sep := range []string{"; ", ": ", ". ", " (", ", try again"} {
			rest, ok := strings.CutPrefix(plain[i:], sep)
			from := i + len(sep)
			if sep == ", try again" && ok {
				from = i + len(", ")
				rest = plain[from:]
			}
			if !ok || !closeStartsRemedy(rest) {
				continue
			}
			if sep == " (" {
				rest, _, _ = strings.Cut(rest, ")")
				return i, why[from : from+len(rest)]
			}
			rest, _, _ = strings.Cut(rest, "; ")
			if end := strings.Index(rest, ". "); end >= 0 && !closeStartsRemedy(rest[end+2:]) {
				rest = rest[:end]
			}
			if strings.Count(rest, ")") > strings.Count(rest, "(") {
				rest, _, _ = strings.Cut(rest, ")")
			}
			rest = strings.TrimSuffix(rest, ", so it will not guess one")
			return i, why[from : from+len(rest)]
		}
	}
	return len(why), ""
}

func closeRemedy(why string) (before, todo string) {
	at, todo := closeRemedyAt(why)
	if todo == "" {
		return why, ""
	}
	if before = why[:at]; at == 0 {
		before = strings.TrimPrefix(why[len(todo):], ": ")
	}
	if plain := closeOutsideQuotes(before); strings.Count(plain, "(") > strings.Count(plain, ")") {
		before += ")"
	}
	if !strings.HasPrefix(todo, "Enter ") {
		todo = strings.ToLower(todo[:1]) + todo[1:]
	}
	todo = strings.ReplaceAll(todo, "try again", ":close NAME")
	if !slices.ContainsFunc([]string{":close", "close it again", "start it again"}, func(done string) bool { return strings.Contains(todo, done) }) {
		todo += ", then :close NAME"
	}
	return before, todo
}

func closeNeverSettles(why string) bool {
	for _, k := range programs.All() {
		if no := k.Rule(programs.Close).Reason; no != "" && strings.Contains(why, no) {
			return true
		}
	}
	return slices.ContainsFunc([]string{
		"Arbor did not start", "not on the list any more", "Arbor has no record", "can't read how it was started",
		"can't carry over", "can't give a new conversation", "path is so long", tmuxdesk.OpenCodeHintWhy,
	}, func(no string) bool { return strings.Contains(why, no) })
}

func (l closeLeft) words(names []string) string {
	s := strings.Join(names, ", ") + ": " + l.why
	if l.todo == "" {
		return s
	}
	todo := l.todo
	if len(names) == 1 {
		todo = strings.ReplaceAll(todo, "NAME", names[0])
	}
	return s + "; " + todo
}

func closeLeftEach(left []closeLeft) []string {
	var out []string
	for _, l := range left {
		out = append(out, l.words([]string{l.name}))
	}
	return out
}

func closeLeftGrouped(left []closeLeft) []string {
	var kinds []closeLeft
	names := map[closeLeft][]string{}
	for _, l := range left {
		k := closeLeft{why: l.why, todo: l.todo}
		if names[k] == nil {
			kinds = append(kinds, k)
		}
		names[k] = append(names[k], l.name)
	}
	var out []string
	for _, k := range kinds {
		out = append(out, k.words(names[k]))
	}
	return out
}

func closeLeftNames(left []closeLeft) []string {
	names := make([]string, len(left))
	for i, l := range left {
		names[i] = l.name
	}
	return []string{strings.Join(names, ", ")}
}

type closePart struct {
	head string
	left []closeLeft
}

func (s *closeSaid) parts() []closePart {
	return slices.DeleteFunc([]closePart{{"Not closed", s.left}, {"Started without an identity", s.bare}}, func(p closePart) bool { return len(p.left) == 0 })
}

func closeBareOf(name, identity string) closeLeft {
	return closeLeft{name: name, why: "its " + identity + " identity can't be brought back", todo: tracking.IdentityWayOut}
}

var closeForms = []func([]closeLeft) []string{closeLeftEach, closeLeftGrouped, closeLeftNames}

func (s *closeSaid) leftLines(width, rows int) []string {
	parts := s.parts()
	if len(parts) == 0 {
		return nil
	}
	var lines []string
	for _, form := range closeForms {
		said := ""
		for _, p := range parts {
			said += p.head + " in " + s.project + ": " + strings.Join(form(p.left), " · ") + ". "
		}
		lines = ui.WrapNote(said+closeLeftReadOnHome, width, len(s.leftOut)+1000)
		if len(lines) <= rows {
			return lines
		}
	}
	return ui.WrapNote(strings.Join(lines, " "), width, rows)
}

func (m *Model) closeLeftRows() []string {
	if m.oneOverlayOpen() || m.height < 12 {
		return nil
	}
	lines := m.home.closeSaid.leftLines(m.width, m.noteRows())
	for i, l := range lines {
		lines[i] = ui.RenderOneNote(l, m.width)
	}
	return lines
}

func (m *Model) withCloseLeft(bottom string) string {
	rows := m.closeLeftRows()
	if len(rows) == 0 {
		return bottom
	}
	out := strings.Join(append(rows, bottom), "\n")
	m.floatRows = strings.Count(out, "\n")
	return out
}

func (m *Model) closeEndShows() bool {
	s := &m.home.closeSaid
	return s.line != "" && len(s.parts()) > 0 && !m.inbox.Open && m.oneListOuter() > 0
}

func (m *Model) closeEndText(width, height int) string {
	s := &m.home.closeSaid
	wrap := func(style func(string) string, text string) []string {
		var out []string
		for _, l := range strings.Split(ansi.Wrap(text, max(1, width-2), ""), "\n") {
			out = append(out, style(" "+l))
		}
		return out
	}
	head := append(wrap(ui.PanelHead, s.head), "")
	if len(s.closed) > 0 {
		head = append(append(head, wrap(ui.PanelText, "Started new: "+strings.Join(s.closed, ", "))...), "")
	}
	tail := append([]string{""}, wrap(ui.PanelDim, closeLeftReadOnHome)...)
	var out []string
	for _, form := range closeForms {
		out = slices.Clone(head)
		for i, p := range s.parts() {
			if i > 0 {
				out = append(out, "")
			}
			out = append(out, wrap(ui.PanelHead, p.head+":")...)
			for _, l := range form(p.left) {
				out = append(out, wrap(ui.PanelText, l)...)
			}
		}
		if out = append(out, tail...); len(out) <= height-m.floatRows {
			break
		}
	}
	return strings.Join(out, "\n")
}

func (s *closeSaid) forget(project, name string) {
	if project == "" || name == "" || len(s.parts()) == 0 {
		*s = closeSaid{}
		return
	}
	if project != s.projectID {
		return
	}
	is := func(l closeLeft) bool { return l.name == name }
	if !slices.ContainsFunc(s.left, is) && !slices.ContainsFunc(s.bare, is) {
		return
	}
	s.left, s.bare = slices.DeleteFunc(slices.Clone(s.left), is), slices.DeleteFunc(slices.Clone(s.bare), is)
	if len(s.parts()) == 0 {
		*s = closeSaid{}
		return
	}
	s.line, s.leftOut = "", closeLeftHome(s.project, s.left)
	s.leftPage, s.barePage = closePage{}, closePage{}
}

func closeLeftHome(project string, left []closeLeft) string {
	if len(left) == 0 {
		return ""
	}
	return closeHomeWords("Not closed", project, left)
}

func closeHomeWords(head, project string, left []closeLeft) string {
	var each []string
	for _, l := range left {
		each = append(each, l.name+" ("+l.why+")")
	}
	return head + " in " + project + ": " + strings.Join(each, "; ")
}

type closePage struct{ from, next int }

func (p *closePage) home(head, project, whole string, left []closeLeft, width int) []string {
	if lines := ui.WrapNote(whole, width, closeAllNoteRows+1); p.from == 0 && (len(lines) <= closeAllNoteRows && closeTodoFits(left, width) || len(left) == 0) {
		p.next = len(left)
		return append(ui.WrapNote(whole, width, closeAllNoteRows), closeTodoLines(left, width, closeAllNoteRows)...)
	}
	p.from = min(p.from, len(left)-1)
	head += " in " + project + ": "
	for p.next = len(left); ; p.next-- {
		rest := ""
		if more := len(left) - p.next; more > 0 {
			rest = "; and " + strconv.Itoa(more) + " more: a key shows them"
		}
		if p.next == p.from+1 {
			return append(closeHomeOne(head, left[p.from], rest, width), closeTodoLines(left[p.from:p.next], width, closeOneTodoRows)...)
		}
		if lines := ui.WrapNote(head+closeHomeGrouped(left[p.from:p.next])+rest, width, closeAllNoteRows+1); len(lines) <= closeAllNoteRows && closeTodoFits(left[p.from:p.next], width) {
			return append(lines, closeTodoLines(left[p.from:p.next], width, closeAllNoteRows)...)
		}
	}
}

func closeHomeOne(head string, l closeLeft, rest string, width int) []string {
	words := strings.Fields(l.why)
	for n := len(words); ; n-- {
		if n < len(words) {
			l.why = strings.TrimRight(strings.Join(words[:n], " "), " ,;:.(") + "…"
		}
		said := head + closeHomeGrouped([]closeLeft{l}) + rest
		if lines := ui.WrapNote(said, width, len(said)+2); len(lines) <= closeOneWhyRows || n == 0 {
			return lines
		}
	}
}

const (
	closeOneWhyRows  = 4
	closeOneTodoRows = 12
)

func closeTodoFits(left []closeLeft, width int) bool {
	lines := closeTodoLines(left, width, closeAllNoteRows)
	return len(lines) == 0 || !strings.HasSuffix(lines[len(lines)-1], "…")
}

func closeHomeGrouped(left []closeLeft) string {
	var whys []string
	names := map[string][]string{}
	for _, l := range left {
		if names[l.why] == nil {
			whys = append(whys, l.why)
		}
		names[l.why] = append(names[l.why], l.name)
	}
	for i, why := range whys {
		whys[i] = strings.Join(names[why], ", ") + " (" + why + ")"
	}
	return strings.Join(whys, "; ")
}

func (s *closeSaid) turnPage() bool {
	more := false
	for _, p := range []struct {
		at  *closePage
		all int
	}{{&s.leftPage, len(s.left)}, {&s.barePage, len(s.bare)}} {
		if p.at.next < p.all {
			p.at.from, more = p.at.next, true
		}
	}
	if !more {
		s.leftPage, s.barePage = closePage{}, closePage{}
	}
	return more
}

func (s *closeSaid) lineNamesAll() bool {
	return !slices.ContainsFunc(s.left, func(l closeLeft) bool { return !strings.Contains(s.line, l.name) })
}

func (s *closeSaid) todoLines(width, rows int) []string { return closeTodoLines(s.left, width, rows) }

func closeTodoLines(left []closeLeft, width, rows int) []string {
	var todo []string
	names := map[string][]string{}
	for _, l := range left {
		if l.todo == "" {
			continue
		}
		if names[l.todo] == nil {
			todo = append(todo, l.todo)
		}
		names[l.todo] = append(names[l.todo], common.CleanLine(l.name, common.MaxTitleRunes))
	}
	if len(todo) == 0 {
		return nil
	}
	var named, plain []string
	for _, t := range todo {
		of := names[t]
		if len(of) == 1 {
			t = strings.ReplaceAll(t, "NAME", of[0])
		}
		plain = append(plain, t)
		if len(of) < len(left) {
			t = strings.Join(of, ", ") + ": " + t
		}
		named = append(named, t)
	}
	if lines := ui.WrapNote("What to do: "+strings.Join(named, " · "), width, rows+1); len(lines) <= rows {
		return lines
	}
	return ui.WrapNote("What to do: "+strings.Join(plain, " · "), width, rows)
}
