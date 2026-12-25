package ui

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	teamSaidOld    = 10 * time.Minute
	teamSaidIndent = "   "
	saidNothingYet = "hasn't said anything yet"
	saidOnlyCode   = "its last message is only code or a table"
	saidNoAge      = "(age not recorded)"
	saidNotRunning = "not running: start it from the list"
)

func teamBottomLines(v TeamView, width int) []string {
	out := []string{fcStyle(fcBorder).Render(" " + strings.Repeat("─", max(0, width-2)))}
	out = append(out, teamPanel(v, width, teamSaidLines)...)
	return append(out, teamLegend())
}

func teamDoneWords(s pipeline.Status) (count, since, short string, cls fcls) {
	count, cls = "✓ nothing done", fcDim
	if len(s.Done) > 0 {
		count, cls = "✓ "+strconv.Itoa(len(s.Done))+" done", fcDone
	}
	since, short = count+" today", count
	if !s.Since.IsZero() {
		since, short = count+" since you looked "+TeamWhen(s.Now, s.Since), count+" since you looked"
	}
	if s.Capped {
		since = count + " in the last " + strconv.Itoa(pipeline.LookedDays) + " days"
		short = since
	}
	return count, since, short, cls
}

func teamDoneCount(s pipeline.Status, room, beside int) (string, fcls) {
	count, since, short, cls := teamDoneWords(s)
	const key = " · d"
	for _, left := range []int{room - beside, room} {
		for _, text := range []string{since + " · " + TeamDoneAllWords, since + key, short + key} {
			if ansi.StringWidth(text) <= left {
				return text, cls
			}
		}
	}
	if len(s.Done) == 0 && ansi.StringWidth(since) <= room {
		return since, cls
	}
	return count + key, cls
}

func teamPanel(v TeamView, width, room int) []string {
	var out []string
	lines := room + 1
	line := func(s string, cls fcls) {
		out = append(out, fcStyle(cls).Render(ansi.Truncate(s, max(1, width-1), "…")))
	}
	n, ok := v.Team.Node(v.Selected)
	switch {
	case !ok:
		line(" nothing selected", fcDim)
	case n.Kind == pipeline.NodeYou:
		if len(n.Needs) == 0 {
			lead := " ▸ " + n.Name + "  "
			line(lead+youWords(v.Team, width-1-ansi.StringWidth(lead)), fcHead)
			break
		}
		line(" ▸ "+n.Name+"  "+plural(len(n.Needs), "question")+" waiting", fcHead)
		for i, nd := range n.Needs {
			if left := len(n.Needs) - i; i == room-1 && left > 1 {
				line(teamSaidIndent+"+"+strconv.Itoa(left)+" more", fcDim)
				break
			}
			what := teamSaidIndent + "◆ " + OneLine(nd.Name)
			if nd.RequestID != "" {
				what += " · a lead's request"
			}
			line(what+": "+labelAge(nd.Line, v.Now, nd.When), fcNeeds)
		}
	case n.Kind == pipeline.NodeStep:
		line(" ▸ "+n.Name+"  step · "+plural(len(n.Items), "piece")+" of work", fcHead)
		for i, it := range n.Items {
			if left := len(n.Items) - i; i == room-1 && left > 1 {
				line(teamSaidIndent+"+"+strconv.Itoa(left)+" more", fcDim)
				break
			}
			line(teamSaidIndent+it.Name(), fcText)
		}
	default:
		who := " ▸ " + teamWho(v.Now, n)
		head := len(out)
		line(who, fcHead)
		text, cls := teamSaid(n), fcText
		switch {
		case n.Said.Kind == pipeline.SaidAsks:
			cls = fcNeeds
		case !n.Running || n.Said.Kind == pipeline.SaidNothing || n.Said.Kind == pipeline.SaidUnread:
			cls = fcDim
		}
		age := saidAge(v.Now, n.Said)
		if from := OneLine(n.Got.Text); from != "" && n.Running {
			got := "got a message from " + from + " " + pipeline.Ago(v.Now, n.Got.At)
			if a := pipeline.Ago(v.Now, n.Said.At); n.Said.Kind == pipeline.SaidWords && a != "" {
				age = "(" + a + ")"
			}
			if room > 1 {
				line(teamSaidIndent+got, fcText)
				room--
			} else {
				text = got + ". " + text
			}
		}
		wide := width - 1 - len(teamSaidIndent)
		hint := v.Page != nil && teamSaidCut(n, text, age, wide, room)
		tail := " · " + TeamReadHint
		beside := hint && ansi.StringWidth(who)+ansi.StringWidth(tail) <= width-1
		below := hint && !beside && room > 1
		if below {
			room--
		}
		if hint && !below {
			out[head] = fcStyle(fcHead).Render(ansi.Truncate(who, max(1, width-1-ansi.StringWidth(tail)), "…")) + fcStyle(fcDim).Render(tail)
		}
		shown := saidLines(text, age, wide, room)
		if n.Said.Exact && n.Running {
			shown = askLines(n.Said, wide, room)
		}
		for _, l := range shown {
			line(teamSaidIndent+l, cls)
		}
		if below {
			line(teamSaidIndent+TeamReadHint, fcDim)
		}
	}
	for len(out) < lines {
		out = append(out, "")
	}
	return out
}

func teamSaidCut(n pipeline.TeamNode, text, tail string, width, room int) bool {
	if !n.Running {
		return false
	}
	if n.Said.Exact {
		about, choices := askRows(n.Said, width)
		return len(about)+len(choices) > max(1, room)
	}
	raw := n.Said.Text
	cut := n.Said.Kind == pipeline.SaidAsks || n.Said.Kind == pipeline.SaidTask
	if cut && strings.HasSuffix(raw, "…") && len([]rune(raw)) == 201 {
		return true
	}
	for _, l := range strings.Split(raw, "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "```") || strings.HasPrefix(l, "|") {
			return true
		}
	}
	if tail != "" {
		text += " " + tail
	}
	return len(strings.Split(ansi.Wrap(text, max(1, width), ""), "\n")) > max(1, room)
}

func teamWho(now time.Time, n pipeline.TeamNode) string {
	parts := []string{OneLine(n.Name)}
	on := ""
	if k := programs.ByID(n.Program); k.Known() {
		on = k.Name
	}
	if model := OneLine(n.Model); model != "" {
		on = strings.TrimSpace(on + " " + model)
	}
	if on != "" {
		parts = append(parts, on)
	}
	state := n.Words
	if a := shortAge(now, n.Since); a != "" && a != "now" && n.Running && !n.SaysHowLong() {
		state += " " + a
	}
	return strings.Join(append(parts, state), " · ")
}

func teamSaid(n pipeline.TeamNode) string {
	if !n.Running {
		return saidNotRunning
	}
	text := saidParagraph(n.Said.Text)
	if text == "" && n.Said.Kind != pipeline.SaidWords {
		text = OneLine(n.Said.Text)
	}
	from := OneLine(n.Said.From)
	switch {
	case text == "" && OneLine(n.Said.Text) != "":
		return saidOnlyCode
	case text == "":
		return saidNothingYet
	case n.Said.Kind == pipeline.SaidTask && from != "":
		return from + " wrote: " + text
	case n.Said.Kind == pipeline.SaidTask:
		return "asked to: " + text
	}
	return text
}

func saidAge(now time.Time, s pipeline.Said) string {
	switch {
	case s.At.IsZero() && s.Kind == pipeline.SaidWords:
		return saidNoAge
	case s.At.IsZero() || now.Sub(s.At) < teamSaidOld:
		return ""
	}
	return "(" + pipeline.Ago(now, s.At) + ")"
}

var (
	saidBlockStart = regexp.MustCompile(`^(#{1,6}|[-*+>•]|\d{1,3}[.)])\s+`)
	saidMark       = regexp.MustCompile(`^(#{1,6}|[-*+>•])\s+`)
	saidEnd        = regexp.MustCompile(`([.!?…][\])"'”’]*(\s+|$))|[。！？]`)
)

func saidParagraph(text string) string {
	var blocks []string
	open, fenced := false, false
	for _, raw := range strings.Split(text, "\n") {
		line := OneLine(raw)
		if strings.HasPrefix(line, "```") {
			fenced, open = !fenced, false
			continue
		}
		if fenced || strings.HasPrefix(line, "|") || strings.Trim(line, "-=*_ ") == "" {
			open = false
			continue
		}
		starts := saidBlockStart.MatchString(line)
		line = strings.TrimSpace(strings.NewReplacer("**", "", "`", "").Replace(saidMark.ReplaceAllString(line, "")))
		if line == "" {
			continue
		}
		if open && !starts {
			blocks[len(blocks)-1] += " " + line
		} else {
			blocks = append(blocks, line)
		}
		open = !strings.HasPrefix(OneLine(raw), "#")
	}
	for i := range blocks[:max(0, len(blocks)-1)] {
		if last, _ := utf8.DecodeLastRuneInString(blocks[i]); !strings.ContainsRune(".!?:;,…。！？", last) {
			blocks[i] += "."
		}
	}
	return strings.Join(blocks, " ")
}

func askWrap(text string, width int) []string {
	if text = strings.TrimSpace(strings.Map(saidSpaces, SafeText(text))); text == "" {
		return nil
	}
	lines := strings.Split(ansi.Wrap(text, max(1, width), ""), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return lines
}

func saidSpaces(r rune) rune {
	if unicode.IsSpace(r) {
		return ' '
	}
	return r
}

func askParts(s pipeline.Said) (about, choices []string) {
	rows := strings.Split(s.Text, "\n")
	at := max(0, len(rows)-s.Choices)
	return rows[:at], rows[at:]
}

func askRows(s pipeline.Said, width int) (about, choices []string) {
	words, options := askParts(s)
	for _, w := range words {
		about = append(about, askWrap(w, width)...)
	}
	return about, askWrap(strings.Join(options, " · "), width)
}

func askLines(s pipeline.Said, width, room int) []string {
	room = max(1, room)
	about, choices := askRows(s, width)
	if len(about)+len(choices) <= room {
		return append(about, choices...)
	}
	words, options := askParts(s)
	if room == 1 {
		return askCut(askWrap(strings.Join(words, " · ")+" · "+strings.Join(options, " · "), width), width, 1)
	}
	keep := min(len(choices), max(1, room/2))
	keep = max(keep, min(len(choices), room-len(about)))
	return append(askCut(about, width, room-keep), askCut(choices, width, keep)...)
}

func askCut(lines []string, width, room int) []string {
	if len(lines) <= room {
		return lines
	}
	out := append([]string(nil), lines[:room]...)
	if room > 0 {
		out[room-1] = ansi.Truncate(out[room-1], max(0, width-1), "") + "…"
	}
	return out
}

func saidLines(text, tail string, width, room int) []string {
	width, room = max(1, width), max(1, room)
	wrap := func(s string) []string {
		if tail != "" {
			s += " " + tail
		}
		lines := strings.Split(ansi.Wrap(s, width, ""), "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		return lines
	}
	if lines := wrap(text); len(lines) <= room {
		return lines
	}
	var best []string
	whole := 0
	for _, end := range saidEnd.FindAllStringIndex(text, -1) {
		lines := wrap(strings.TrimSpace(text[:end[1]]))
		if len(lines) > room {
			break
		}
		best, whole = lines, utf8.RuneCountInString(text[:end[1]])
	}
	runes := []rune(text)
	low, high := 0, len(runes)
	for low < high {
		mid := (low + high + 1) / 2
		if len(wrap(strings.TrimSpace(string(runes[:mid]))+"…")) <= room {
			low = mid
		} else {
			high = mid - 1
		}
	}
	if best != nil && whole*2 >= low {
		return best
	}
	cut := string(runes[:low])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	lines := wrap(strings.TrimSpace(cut) + "…")
	return lines[:min(room, len(lines))]
}
