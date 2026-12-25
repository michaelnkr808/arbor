package ui

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

const (
	TeamReadHint        = "Space reads it all"
	PipelineWholeRest   = "Arbor keeps only this much. The rest is in the agent: Enter opens it."
	PipelineWholeHanded = "Arbor keeps only the start of a handed message: its first line, at most 160 characters. Anything more is in the agent: Enter opens it."
	wholeTab            = "    "
	wholeHead           = 3
)

var wholeLead = regexp.MustCompile(`^\s*(?:(?:[-*+>•]|\d{1,3}[.)])\s+)?`)

func PipelineWholeNote(s pipeline.Said, recap string) string {
	switch {
	case s.Kind == pipeline.SaidTask && (!s.At.IsZero() || s.From != ""):
		return PipelineWholeHanded
	case pipelineKeptCut(s, recap):
		return PipelineWholeRest
	}
	return ""
}

func pipelineKeptCut(s pipeline.Said, recap string) bool {
	if s.Exact || !strings.HasSuffix(strings.TrimSpace(s.Text), "…") {
		return false
	}
	least := 0
	switch {
	case s.Kind == pipeline.SaidAsks:
		least = 150
	case s.Kind == pipeline.SaidWords && recap != "" && s.Text == recap:
		least = 390
	case s.Kind == pipeline.SaidWords:
		least = 1900
	default:
		return false
	}
	return len([]rune(s.Text)) >= least
}

func PipelineWholeHead(now time.Time, n pipeline.TeamNode, width int) []string {
	return wholeHeadLines(teamWho(now, n), wholeAge(now, n), width)
}

func PipelineWholeGoneHead(name string, width int) []string {
	return wholeHeadLines(OneLine(name), "", width)
}

func wholeHeadLines(who, age string, width int) []string {
	room := max(1, width-1)
	if age != "" {
		age += " · "
	}
	age += "Space or Esc goes back"
	return []string{
		fcStyle(fcHead).Render(ansi.Truncate(" ▸ "+who, room, "…")),
		fcStyle(fcDim).Render(ansi.Truncate(teamSaidIndent+age, room, "…")),
		"",
	}
}

func wholeAge(now time.Time, n pipeline.TeamNode) string {
	if !n.Running {
		return ""
	}
	what := ""
	switch n.Said.Kind {
	case pipeline.SaidAsks:
		what = "asks you"
	case pipeline.SaidWords:
		what = "last message"
	case pipeline.SaidTask:
		what = "the task it was given"
	case pipeline.SaidNothing, pipeline.SaidUnread:
		return ""
	}
	switch a := pipeline.Ago(now, n.Said.At); {
	case a == "now":
		return what + " · just now"
	case a != "":
		return what + " · " + a
	}
	return what + " · age not recorded"
}

func PipelineWholeGone(name string, width int) []string {
	body := wholeBody{width: width}
	body.add(OneLine(name)+" is not on the diagram any more. Space or Esc goes back to the diagram.", fcDim)
	return body.lines
}

type PipelineWholePlace struct {
	Line    string
	No, Off int
}

type wholeBody struct {
	width, no int
	lines     []string
	places    []PipelineWholePlace
}

func (b *wholeBody) add(text string, cls fcls) {
	lines, places := wholeWrap(text, b.width, cls)
	for i := range places {
		places[i].No += b.no
	}
	b.no += strings.Count(text, "\n") + 1
	b.lines, b.places = append(b.lines, lines...), append(b.places, places...)
}

func PipelineWholeFind(places []PipelineWholePlace, at PipelineWholePlace) int {
	line := -1
	for _, p := range places {
		if p.Line == at.Line && p.Line != "" && (line < 0 || max(p.No-at.No, at.No-p.No) < max(line-at.No, at.No-line)) {
			line = p.No
		}
	}
	found := -1
	for i, p := range places {
		if p.No == line && p.Line == at.Line && p.Off <= at.Off {
			found = i
		}
	}
	return found
}

func PipelineWholeBody(now time.Time, n pipeline.TeamNode, note string, stopped bool, width int) ([]string, []PipelineWholePlace) {
	out := wholeBody{width: width}
	if stopped {
		out.add(OneLine(n.Name)+" is not running. This is the last Arbor saw of it: start it from the list.", fcNeeds)
		out.add("", fcText)
	}
	if from := OneLine(n.Got.Text); from != "" && n.Running {
		out.add("got a message from "+from+" "+pipeline.Ago(now, n.Got.At), fcText)
		out.add("", fcText)
	}
	cls := fcText
	switch {
	case n.Said.Kind == pipeline.SaidAsks:
		cls = fcNeeds
	case !n.Running || n.Said.Kind == pipeline.SaidNothing || n.Said.Kind == pipeline.SaidUnread:
		cls = fcDim
	}
	text := wholeClean(n.Said.Text)
	switch {
	case !n.Running:
		out.add(saidNotRunning, cls)
	case text == "":
		out.add(saidNothingYet, cls)
	default:
		switch {
		case n.Said.Kind == pipeline.SaidTask && OneLine(n.Said.From) != "":
			out.add(OneLine(n.Said.From)+" wrote:", fcDim)
		case n.Said.Kind == pipeline.SaidTask:
			out.add("asked to:", fcDim)
		}
		out.add(text, cls)
		if note != "" {
			if stopped {
				note = strings.Replace(note, ": Enter opens it.", ", which is not running.", 1)
			}
			out.add("", fcText)
			out.add(note, fcDim)
		}
	}
	return out.lines, out.places
}

func wholeClean(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) ||
			unicode.Is(unicode.Variation_Selector, r) {
			return -1
		}
		return r
	}, SafeText(strings.ReplaceAll(text, "\r\n", "\n")))
	lines := strings.Split(strings.ReplaceAll(text, "\t", wholeTab), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}

func wholeWrap(text string, width int, cls fcls) ([]string, []PipelineWholePlace) {
	room := max(1, width-1-len(teamSaidIndent))
	var out []string
	var places []PipelineWholePlace
	fenced := false
	no, line, off := 0, "", 0
	add := func(s string) {
		if i := strings.Index(line[off:], strings.TrimSpace(s)); i > 0 {
			off += i
		}
		places = append(places, PipelineWholePlace{Line: line, No: no, Off: off})
		off = min(len(line), off+len(strings.TrimSpace(s)))
		if s != "" {
			s = teamSaidIndent + fcStyle(cls).Render(s)
		}
		out = append(out, s)
	}
	for no, line = range strings.Split(text, "\n") {
		off = 0
		fence := strings.HasPrefix(strings.TrimSpace(line), "```")
		if fence {
			fenced = !fenced
		}
		if ansi.StringWidth(line) <= room {
			add(line)
			continue
		}
		if fenced || fence || strings.HasPrefix(strings.TrimSpace(line), "|") {
			for _, l := range strings.Split(ansi.Hardwrap(line, room, true), "\n") {
				add(l)
			}
			continue
		}
		lead := wholeLead.FindString(line)
		indent := ansi.StringWidth(lead)
		if indent > room/2 {
			lead, indent = "", 0
		}
		for i, l := range strings.Split(ansi.Wrap(line[len(lead):], room-indent, ""), "\n") {
			if i == 0 {
				add(lead + strings.TrimRight(l, " "))
				continue
			}
			add(strings.Repeat(" ", indent) + strings.TrimSpace(l))
		}
	}
	return out, places
}

func PipelineWholeRoom(height int) int {
	return max(1, height-wholeHead-1)
}

func RenderPipelineWhole(head, body []string, top, width, height int) []string {
	width, height = max(1, width), max(1, height)
	room := PipelineWholeRoom(height)
	top = max(0, min(top, len(body)-room))
	end := min(len(body), top+room)
	out := append([]string(nil), head...)
	out = append(out, body[top:end]...)
	for len(out) < wholeHead+room {
		out = append(out, "")
	}
	var more []string
	if top > 0 {
		more = append(more, "↑ "+strconv.Itoa(top)+" more")
	}
	if rest := len(body) - end; rest > 0 {
		more = append(more, "↓ "+strconv.Itoa(rest)+" more")
	}
	if len(more) > 0 {
		out = append(out, fcStyle(fcDim).Render(teamSaidIndent+strings.Join(more, " · ")))
	}
	for len(out) < height {
		out = append(out, "")
	}
	out = out[:height]
	for i := range out {
		out[i] = ThemePad(ansi.Truncate(out[i], width, "…"), width, "")
	}
	return out
}
