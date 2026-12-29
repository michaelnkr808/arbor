package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

type lightPlace struct {
	kind  pipeline.LightKind
	first spot
	last  spot
	cells int
	place float64
}

type LightPage struct {
	team          pipeline.Team
	width, height int
	wide          *teamLayout
	out           *outPage
	still         map[spot]fcell
	lit           map[int]bool
	paths         map[string][]spot
	places        []lightPlace
	fade          float64
	glide         bool
	rows          []string
}

func (p *LightPage) Project() string { return p.team.Project.ID }

func (p *LightPage) Team() pipeline.Team { return p.team }

func (p *LightPage) Rows() []string { return slices.Clone(p.rows) }

func OnPage(row string) string {
	open := themeOpen()
	row = strings.ReplaceAll(row, "\x1b[0m", "\x1b[0m"+open)
	row = strings.ReplaceAll(row, "\x1b[m", "\x1b[m"+open)
	return strings.TrimPrefix(DrawLogos(open+row), open)
}

func (p *LightPage) begin(v TeamView, width, height int) {
	*p = LightPage{team: v.Team, width: width, height: height, still: map[spot]fcell{}, lit: map[int]bool{}, paths: map[string][]spot{}, glide: LightsGlide()}
}

func (p *LightPage) BoxAt(x, y int) (string, bool) {
	if y < 0 || y >= len(p.rows) || x < 0 || x >= p.width {
		return "", false
	}
	switch {
	case p.wide != nil:
		for id, b := range p.wide.boxes {
			if x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h {
				return id, true
			}
		}
	case p.out != nil && y < len(p.out.rows):
		for _, s := range p.out.rows[y].spans {
			if x >= s.from && x < s.to {
				return s.id, true
			}
		}
	}
	return "", false
}

func (p *LightPage) Layout() string {
	var b strings.Builder
	b.WriteString(p.team.Project.ID)
	switch {
	case p.wide != nil:
		for _, id := range slices.Sorted(maps.Keys(p.wide.boxes)) {
			fmt.Fprint(&b, " ", id, p.wide.boxes[id])
		}
	case p.out != nil:
		for y, l := range p.out.rows {
			for _, s := range l.spans {
				fmt.Fprint(&b, " ", y, s)
			}
		}
	}
	return b.String()
}

func (p *LightPage) Ready() bool { return p.wide != nil || p.out != nil }

func (p *LightPage) pathsOf(lights []pipeline.Light) []litPath {
	if p.wide != nil {
		return litPaths(p.team, p.wide.wires, lights, p.wide.at, p.paths)
	}
	return litPaths(p.team, p.out.wires, lights, p.out.at, p.paths)
}

func (p *LightPage) draw(lights []pipeline.Light, fade float64) (touched map[int]bool, lit bool) {
	for s, cell := range p.still {
		p.wide.c.cells[s.row][s.col] = cell
	}
	clear(p.still)
	paths := p.pathsOf(lights)
	p.places, p.fade = p.placesOf(paths), fade
	touched, p.lit = p.lit, map[int]bool{}
	p.wide.v.Fade = fade
	p.wide.light(p.team, paths, func(s spot) {
		p.lit[s.row] = true
		if _, kept := p.still[s]; !kept {
			p.still[s] = p.wide.c.cells[s.row][s.col]
		}
	})
	maps.Copy(touched, p.lit)
	return touched, len(paths) > 0
}

func (p *LightPage) dabs(lights []pipeline.Light, fade float64) (on map[int]map[int]dab, lit bool) {
	paths := p.pathsOf(lights)
	p.places, p.fade = p.placesOf(paths), fade
	on = p.out.dabs(paths, fade)
	p.lit = map[int]bool{}
	for i := range on {
		p.lit[i] = true
	}
	return on, len(paths) > 0
}

func (p *LightPage) placesOf(paths []litPath) []lightPlace {
	out := make([]lightPlace, 0, len(paths))
	for _, l := range paths {
		out = append(out, lightPlace{kind: l.kind, first: l.cells[0], last: l.cells[len(l.cells)-1], cells: len(l.cells), place: l.place(p.glide)})
	}
	return out
}

func (p *LightPage) Move(lights []pipeline.Light, fade float64) (rows map[int]string, lit bool) {
	if !p.Ready() {
		return nil, false
	}
	paths := p.pathsOf(lights)
	if fade == p.fade && slices.Equal(p.placesOf(paths), p.places) {
		return nil, len(paths) > 0
	}
	rows = map[int]string{}
	if p.wide != nil {
		touched, lit := p.draw(lights, fade)
		for i := range touched {
			rows[i] = p.fit(p.wide.c.line(i))
		}
		return rows, lit
	}
	touched := p.lit
	on, lit := p.dabs(lights, fade)
	maps.Copy(touched, p.lit)
	for i := range touched {
		if i < p.height {
			rows[i] = p.fit(p.out.line(i, on[i]))
		}
	}
	return rows, lit
}

func (p *LightPage) fit(line string) string {
	return ThemePad(ansi.Truncate(line, p.width, ""), p.width, "")
}
