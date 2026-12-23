package ui

import (
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

const askWire = pipeline.YouID + "\x00ask"

const plainLight = '•'

const (
	minFadeContrast = 3.0
	mostFade        = 0.55
	pathDim         = 0.6
)

func PlainTerminal() bool { return lipgloss.ColorProfile() == termenv.Ascii }

type paint struct {
	on, bold bool
	color    lipgloss.Color
}

func (p paint) style(cls fcls) lipgloss.Style {
	if !p.on {
		return fcStyle(cls)
	}
	return ThemeOn(p.color).Bold(p.bold)
}

func clsColour(cls fcls) lipgloss.Color {
	if c, ok := fcStyle(cls).GetForeground().(lipgloss.Color); ok {
		return c
	}
	return ThemeText
}

func FadeColour(c lipgloss.Color, level float64) lipgloss.Color {
	if level <= 0 {
		return c
	}
	own, ok1 := parseHex(string(c))
	bg, ok2 := parseHex(string(ThemeBG))
	if !ok1 || !ok2 {
		if level > 0.5 {
			return ThemeDim
		}
		return c
	}
	most := deepestFade(lipgloss.ColorProfile(), own, bg)
	if most <= 0 {
		return c
	}
	return blend(own, bg, min(1, level)*most).color()
}

type fadeKey struct {
	profile termenv.Profile
	own, bg rgb
}

var fadeDepths sync.Map

func deepestFade(profile termenv.Profile, own, bg rgb) float64 {
	key := fadeKey{profile, own, bg}
	if v, ok := fadeDepths.Load(key); ok {
		return v.(float64)
	}
	back := shownColour(profile, bg)
	worst := func(c rgb) float64 { return min(contrast(c, bg), contrast(c, back)) }
	readable := func(most float64) bool {
		for level := 1; level <= 20; level++ {
			if worst(shownColour(profile, blend(own, bg, most*float64(level)/20))) < minFadeContrast {
				return false
			}
		}
		return true
	}
	most := mostFade
	for most > 0 && !readable(most) {
		most -= 0.05
	}
	fadeDepths.Store(key, most)
	return most
}

func shownColour(profile termenv.Profile, c rgb) rgb {
	if profile != termenv.ANSI256 && profile != termenv.ANSI {
		return c
	}
	if shown, ok := parseHex(termenv.ConvertToRGB(profile.Color(string(c.color()))).Hex()); ok {
		return shown
	}
	return c
}

func lit(base, light lipgloss.Color, by float64) lipgloss.Color {
	a, ok1 := parseHex(string(base))
	b, ok2 := parseHex(string(light))
	if !ok1 || !ok2 {
		if by >= 0.5 {
			return light
		}
		return base
	}
	return blend(a, b, min(1, by)).color()
}

type spot struct{ row, col int }

type wires map[[2]string][]spot

func (w wires) add(a, b string, corners ...spot) {
	var path []spot
	for i, c := range corners {
		if i == 0 {
			path = append(path, c)
			continue
		}
		for at := path[len(path)-1]; at != c; {
			switch {
			case at.col < c.col:
				at.col++
			case at.col > c.col:
				at.col--
			case at.row < c.row:
				at.row++
			default:
				at.row--
			}
			path = append(path, at)
		}
	}
	w[[2]string{a, b}] = path
}

func (w wires) between(a, b string) []spot {
	if p, ok := w[[2]string{a, b}]; ok {
		return p
	}
	p := w[[2]string{b, a}]
	out := make([]spot, 0, len(p))
	for i := len(p) - 1; i >= 0; i-- {
		out = append(out, p[i])
	}
	return out
}

func (w wires) along(t pipeline.Team, l pipeline.Light) []spot {
	route := l.Route
	if l.Kind == pipeline.LightNeed && len(route) > 0 {
		if p, ok := w[[2]string{route[0], askWire}]; ok {
			return p
		}
		route = t.Route(route[0], pipeline.YouID)
	}
	var out []spot
	steps := t.Steps()
	at := func(id string) int {
		for i, s := range steps {
			if s.ID == id {
				return i
			}
		}
		return -1
	}
	for i := 1; i < len(route); i++ {
		a, b := at(route[i-1]), at(route[i])
		if a < 0 || b < 0 {
			out = append(out, w.between(route[i-1], route[i])...)
			continue
		}
		for ; a < b; a++ {
			out = append(out, w.between(steps[a].ID, steps[a+1].ID)...)
		}
		for ; a > b; a-- {
			out = append(out, w.between(steps[a].ID, steps[a-1].ID)...)
		}
	}
	return out
}

func wireRune(r rune) bool {
	return strings.ContainsRune("─│┄┆═║╭╮╰╯├┤┬┴┼╔╗╚╝╠╣╦╩╬╪╫╟╢◀▶▲▼", r)
}

func arrowRune(r rune) bool { return strings.ContainsRune("◀▶▲▼", r) }

func glowOf(kind pipeline.LightKind, behind, tail int) float64 {
	switch kind {
	case pipeline.LightWork:
		if behind < 0 {
			behind = -behind
		}
		if behind < 3 {
			return []float64{0.9, 0.55, 0.25}[behind]
		}
		return 0
	case pipeline.LightPass, pipeline.LightNeed:
	}
	if behind < 0 || behind > tail {
		return 0
	}
	return 1 - float64(behind)/float64(tail+1)
}

func paintLights(t pipeline.Team, w wires, lights []pipeline.Light, at func(spot) (rune, fcls, bool), set func(spot, paint, bool), seen func()) {
	for _, l := range lights {
		var path []spot
		for _, s := range w.along(t, l) {
			if r, _, ok := at(s); ok && wireRune(r) {
				path = append(path, s)
			}
		}
		if len(path) == 0 {
			continue
		}
		seen()
		head := min(len(path)-1, max(0, int(l.At*float64(len(path)))))
		tail := max(3, len(path)/10)
		for i, s := range path {
			_, cls, _ := at(s)
			base := clsColour(cls)
			glow := glowOf(l.Kind, head-i, tail)
			switch l.Kind {
			case pipeline.LightNeed:
				p := paint{on: true, color: FadeColour(ThemeNeeds, pathDim)}
				if glow > 0 {
					p = paint{on: true, bold: i == head, color: lit(p.color, ThemeNeeds, glow)}
				}
				set(s, p, i == head)
			case pipeline.LightWork:
				if glow > 0 {
					set(s, paint{on: true, color: lit(base, ThemeWorking, glow)}, i == head)
				}
			case pipeline.LightPass:
				if glow > 0 {
					set(s, paint{on: true, bold: i == head, color: lit(base, ThemeText, glow)}, i == head)
				}
			}
		}
	}
}

func fadedCls(cls fcls, level float64) paint {
	return paint{on: true, bold: fcStyle(cls).GetBold(), color: FadeColour(clsColour(cls), level)}
}

func (L *teamLayout) light(t pipeline.Team) {
	c, plain := L.c, PlainTerminal()
	paintLights(t, L.wires, L.v.Lights, func(s spot) (rune, fcls, bool) {
		if s.row < 0 || s.row >= c.h || s.col < 0 || s.col >= c.w {
			return 0, fcText, false
		}
		cell := c.cells[s.row][s.col]
		return cell.r, cell.cls, !cell.text || arrowRune(cell.r)
	}, func(s spot, p paint, head bool) {
		cell := &c.cells[s.row][s.col]
		cell.paint = p
		if plain && head && !arrowRune(cell.r) {
			cell.r = plainLight
		}
	}, L.v.lit)
	b, ok := L.boxes[pipeline.YouID]
	if !ok || t.Needs == 0 || L.v.Fade <= 0 || plain {
		return
	}
	for row := max(0, b.y); row < min(c.h, b.y+b.h); row++ {
		for col := max(0, b.x); col < min(c.w, b.x+b.w); col++ {
			if row == b.y || row == b.y+b.h-1 || col == b.x || col == b.right() {
				cell := &c.cells[row][col]
				cell.paint = fadedCls(cell.cls, L.v.Fade)
			}
		}
	}
}

type mark struct {
	a, b     string
	from, to int
}

func (l outLine) cell(col int) (rune, fcls, bool) {
	at := 0
	for _, p := range l.g {
		w := ansi.StringWidth(p.s)
		if col >= at+w {
			at += w
			continue
		}
		for _, r := range p.s {
			if rw := ansi.StringWidth(string(r)); col < at+rw {
				return r, p.cls, true
			} else {
				at += rw
			}
		}
	}
	return 0, fcText, false
}

type dab struct {
	paint
	head bool
}

func outlinePaint(v TeamView, rows []outLine, width int) []map[int]dab {
	if len(v.Lights) == 0 && v.Fade <= 0 {
		return nil
	}
	out := make([]map[int]dab, len(rows))
	w := wires{}
	for i, l := range rows {
		out[i] = map[int]dab{}
		for _, m := range l.marks {
			if m.b == "" {
				if v.Team.Needs > 0 && v.Fade > 0 && !PlainTerminal() {
					for col := m.from; col < m.to; col++ {
						if _, cls, ok := l.cell(col); ok {
							out[i][col] = dab{paint: fadedCls(cls, v.Fade)}
						}
					}
				}
				continue
			}
			w.add(m.a, m.b, spot{i, m.from}, spot{i, m.to})
		}
	}
	paintLights(v.Team, w, v.Lights, func(s spot) (rune, fcls, bool) {
		if s.col >= width-1 {
			return 0, fcText, false
		}
		return rows[s.row].cell(s.col)
	}, func(s spot, p paint, head bool) {
		out[s.row][s.col] = dab{paint: p, head: head}
	}, v.lit)
	return out
}

func (g segs) renderLit(width int, dabs map[int]dab) string {
	if len(dabs) == 0 {
		return g.render(width)
	}
	plain := PlainTerminal()
	var b strings.Builder
	col := 0
	for _, p := range g {
		var run strings.Builder
		cur := paint{}
		flush := func() {
			if run.Len() > 0 {
				b.WriteString(cur.style(p.cls).Render(run.String()))
				run.Reset()
			}
		}
		for _, r := range p.s {
			d := dabs[col]
			if d.paint != cur {
				flush()
				cur = d.paint
			}
			if plain && d.head && !arrowRune(r) {
				r = plainLight
			}
			run.WriteRune(r)
			col += ansi.StringWidth(string(r))
		}
		flush()
	}
	return ansi.Truncate(b.String(), width, "…")
}

func shiftDabs(dabs map[int]dab) map[int]dab {
	out := map[int]dab{}
	for col, d := range dabs {
		if col > 0 {
			out[col-1] = d
		}
	}
	return out
}

func chipMarks(steps []pipeline.TeamNode, id string, from, to int) []mark {
	var out []mark
	if to <= from {
		return nil
	}
	for _, s := range steps {
		out = append(out, mark{a: id, b: s.ID, from: from, to: to})
	}
	return out
}

func (v TeamView) lit() {
	if v.Lit != nil {
		*v.Lit = true
	}
}
