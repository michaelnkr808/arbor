package ui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type SearchMark struct{ Start, End int }

type SearchRow struct {
	Project, Agent string
	When, Who      string
	Text           string
	Marks          []SearchMark
	Program        ProgramBadge
}

type SearchView struct {
	Query    string
	Typing   bool
	Status   string
	Rows     []SearchRow
	Selected int
}

func RenderSearch(v SearchView, width, height int) []string {
	width, height = max(1, width), max(1, height)
	prompt := ThemeOn(ThemeAccent).Render(" › ")
	query := ThemeOn(ThemeText).Render(searchSafe(v.Query))
	if v.Typing {
		query += ThemeOn(ThemeAccent).Render("█")
	}
	line := prompt + query
	if over := ansi.StringWidth(line) - width; over > 0 {
		line = prompt + ansi.TruncateLeft(query, over+1, "…")
	}
	out := []string{ThemePad(line, width, "")}
	for _, l := range WrapNote(searchSafe(v.Status), max(1, width-1), 2) {
		out = append(out, ThemePad(ThemeOn(ThemeDim).Render(" "+l), width, ""))
	}
	out = append(out, ThemePad("", width, ""))
	room := height - len(out)
	if room < 2 || len(v.Rows) == 0 {
		return out[:min(len(out), height)]
	}
	shown := room / 2
	start := 0
	if v.Selected >= shown {
		start = v.Selected - shown + 1
	}
	for i := start; i < len(v.Rows) && i < start+shown; i++ {
		out = append(out, searchRowLines(v.Rows[i], width, i == v.Selected)...)
	}
	return out
}

func searchRowLines(r SearchRow, width int, selected bool) []string {
	first := searchHead(r, width, selected)
	bg, margin := rowLook(selected)
	plain := lipgloss.NewStyle().Foreground(ThemeText).Background(bg)
	mark := lipgloss.NewStyle().Foreground(ThemeAccent).Background(bg).Bold(true).Underline(true)
	runes := []rune(searchSafe(r.Text))
	marks := r.Marks
	room := max(0, width-4)
	if len(marks) > 0 {
		ms, me := min(max(0, marks[0].Start), len(runes)), min(max(0, marks[0].End), len(runes))
		if ms < me && ansi.StringWidth(string(runes[:me])) > room {
			from := ms
			for from > 0 && ansi.StringWidth(string(runes[from-1:me]))+1 <= room && ansi.StringWidth(string(runes[from-1:ms])) <= room/3 {
				from--
			}
			runes = append([]rune("…"), runes[from:]...)
			shifted := make([]SearchMark, 0, len(marks))
			for _, mk := range marks {
				if mk.End > from {
					shifted = append(shifted, SearchMark{max(mk.Start, from) - from + 1, mk.End - from + 1})
				}
			}
			marks = shifted
		}
	}
	var b strings.Builder
	at := 0
	for _, mk := range marks {
		s, e := max(at, min(mk.Start, len(runes))), min(mk.End, len(runes))
		if s >= e {
			continue
		}
		b.WriteString(plain.Render(string(runes[at:s])))
		b.WriteString(mark.Render(string(runes[s:e])))
		at = e
	}
	b.WriteString(plain.Render(string(runes[at:])))
	body := plain.Render("   ") + ansi.Truncate(b.String(), room, "…")
	return []string{first, ThemePad(margin+body, width, bg)}
}

func searchHead(r SearchRow, width int, selected bool) string {
	head := searchSafe(r.Project) + " · " + searchSafe(r.Agent)
	tag := searchSafe(r.When) + " · " + searchSafe(r.Who)
	sign := searchSafe(r.Program.Sign())
	if sign == "" {
		return panelTagRow("", " "+head, tag, width, selected, false)
	}
	bg, margin := rowLook(selected)
	on := func(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c).Background(bg) }
	room := max(0, width-2)
	lead := on(ThemeText).Render(" ") + on(ProgramColour(r.Program.ID)).Render(sign) + on(ThemeText).Render(" ")
	leadW := 1 + ansi.StringWidth(sign) + 1
	headW, tagW := ansi.StringWidth(head), 2+ansi.StringWidth(tag)
	if leadW+headW+tagW > room {
		if room-leadW-tagW >= 8 {
			head = ansi.Truncate(head, room-leadW-tagW, "…")
		} else {
			tag = ""
			head = ansi.Truncate(head, max(0, room-leadW), "…")
		}
	}
	body := lead + on(ThemeText).Render(head)
	if tag != "" {
		body += on(ThemeDim).Render("  " + tag)
	}
	return ThemePad(margin+ansi.Truncate(body, room, ""), width, bg)
}

func searchSafe(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) ||
			unicode.Is(unicode.Variation_Selector, r) || r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069 {
			return ' '
		}
		return r
	}, s)
}
