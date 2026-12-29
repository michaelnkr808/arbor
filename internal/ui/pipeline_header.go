package ui

import (
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

type PipelineStatusView struct {
	Status   pipeline.Status
	DoneOpen bool
	DoneTop  int
}

func PipelineDoneRoom(width, height int) int {
	return max(1, height-1)
}

func RenderPipelineDone(v PipelineStatusView, width, height int) []string {
	width, height = max(1, width), max(1, height)
	out := []string{ThemePad(ansi.Truncate(headerDoneLine(v.Status, width, v.DoneOpen), width, "…"), width, "")}
	if room := height - len(out); room > 0 {
		for _, l := range teamDoneBody(v, width, room) {
			out = append(out, ThemePad(ansi.Truncate(l, width, "…"), width, ""))
		}
	}
	for len(out) < height {
		out = append(out, ThemePad(ThemeOn(ThemeText).Render(""), width, ""))
	}
	return out[:height]
}

var TeamCappedWords = "counting only the last " + strconv.Itoa(pipeline.LookedDays) + " days"

const TeamDoneAllWords = "d lists all"

func doneCounts(s pipeline.Status) string {
	var counts []string
	if s.Merged > 0 {
		n := strconv.Itoa(s.Merged)
		if s.MergedMore {
			n += "+"
		}
		counts = append(counts, n+" merged")
	}
	if s.Runs > 0 {
		counts = append(counts, strconv.Itoa(s.Runs)+" ended")
	}
	if s.Reports > 0 {
		counts = append(counts, strconv.Itoa(s.Reports)+" worker DONE")
	}
	if s.Results > 0 {
		counts = append(counts, plural(s.Results, "pull request result"))
	}
	return strings.Join(counts, " · ")
}

func headerDoneLine(s pipeline.Status, width int, open bool) string {
	title := TeamDoneTitle(s)
	if s.Capped {
		title += " · " + TeamCappedWords
	}
	if len(s.Done) == 0 {
		return teamTitle(title, "nothing yet")
	}
	rest := doneCounts(s) + " · " + TeamDoneAllWords
	if open {
		rest = doneCounts(s) + " · d or Esc goes back to the diagram"
	}
	return teamTitle(teamDoneTitleFor(s, rest, width), rest)
}

func teamDoneSpan(v PipelineStatusView, room int) (start, end int) {
	start = min(max(0, v.DoneTop), max(0, len(v.Status.Done)-room))
	return start, min(len(v.Status.Done), start+room)
}

func teamDoneMore(i, start, end, total int) (above, below bool) {
	above = i == start && start > 0
	return above, !above && i == end-1 && end < total
}

func PipelineDoneClicks(v PipelineStatusView, width, height int) []int {
	room := PipelineDoneRoom(width, height)
	start, end := teamDoneSpan(v, room)
	tops := []int{-1}
	for i := start; i < end; i++ {
		top := -1
		if above, _ := teamDoneMore(i, start, end, len(v.Status.Done)); !above {
			if to := teamDoneTopFor(v, i, room); to != start {
				top = to
			}
		}
		tops = append(tops, top)
	}
	return tops
}

func teamDoneTopFor(v PipelineStatusView, row, room int) int {
	current, _ := teamDoneSpan(v, room)
	for v.DoneTop = row; v.DoneTop >= 0; v.DoneTop-- {
		start, end := teamDoneSpan(v, room)
		above, below := teamDoneMore(row, start, end, len(v.Status.Done))
		if row >= start && row < end && !above && !below {
			return start
		}
	}
	return current
}

func teamDoneBody(v PipelineStatusView, width, room int) []string {
	done := v.Status.Done
	if len(done) == 0 {
		return []string{ThemeOn(ThemeDim).Render(" Nothing done in this time yet.")}
	}
	start, end := teamDoneSpan(v, room)
	var out []string
	for i := start; i < end; i++ {
		line := teamDoneItem(v.Status, done[i], width)
		switch above, below := teamDoneMore(i, start, end, len(done)); {
		case above:
			line = ThemeOn(ThemeDim).Render(" ↑ " + strconv.Itoa(start+1) + " more")
		case below:
			line = ThemeOn(ThemeDim).Render(" ↓ " + strconv.Itoa(len(done)-end+1) + " more")
		}
		out = append(out, line)
	}
	return out
}

func teamTitle(title, rest string) string {
	return " " + ThemeOn(ThemeAccent).Render(title) + ThemeOn(ThemeText).Render(" · "+rest)
}

func TeamWhen(now, t time.Time) string {
	t = t.In(now.Location())
	switch {
	case pipeline.StartOfDay(t).Equal(pipeline.StartOfDay(now)):
		return t.Format("15:04")
	case now.Sub(t) < 6*24*time.Hour:
		return t.Format("Mon 15:04")
	}
	return t.Format("Jan 2 15:04")
}

func TeamDoneTitle(s pipeline.Status) string {
	if s.Since.IsZero() {
		return "DONE TODAY"
	}
	ago := pipeline.Ago(s.Now, s.Since)
	if ago == "now" {
		ago = "just now"
	}
	return "DONE SINCE YOU LOOKED (" + TeamWhen(s.Now, s.Since) + ", " + ago + ")"
}

func teamDoneTitleFor(s pipeline.Status, rest string, width int) string {
	title := TeamDoneTitle(s)
	if s.Capped {
		title += " · " + TeamCappedWords
	}
	fits := func(t string) bool { return ansi.StringWidth(" "+t+" · "+rest) <= width }
	if fits(title) || s.Since.IsZero() {
		return title
	}
	if title = TeamDoneTitle(s); fits(title) {
		return title
	}
	return "DONE SINCE " + TeamWhen(s.Now, s.Since)
}

func teamDoneItem(s pipeline.Status, d pipeline.DoneItem, width int) string {
	return teamItem(ThemeOn(ThemeDone).Render("✓"), d.Text, d.Project, TeamWhen(s.Now, d.At), width)
}

func teamItem(mark, what, project, right string, width int) string {
	right = OneLine(right)
	tail := ""
	if project != "" {
		tail = "  " + OneLine(project)
	}
	if right != "" {
		tail += "  " + right
	}
	room := max(1, width-4-ansi.StringWidth(tail)-1)
	return "   " + mark + " " + ThemeOn(ThemeText).Render(teamFit(OneLine(what), room)) + ThemeOn(ThemeDim).Render(tail)
}

func teamFit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}
