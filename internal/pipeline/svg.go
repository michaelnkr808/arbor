package pipeline

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	svgCell    = 8
	svgRow     = 22
	svgPad     = 24
	svgBg      = "#161b18"
	svgText    = "#e4e8e5"
	svgDim     = "#8b938e"
	svgAccent  = "#6fcf97"
	svgAmber   = "#e0b252"
	svgLine    = "#3a423d"
	svgFontCSS = "ui-monospace, Menlo, Consolas, monospace"
)

func TracksSVG(t Tracks) []byte {
	l := TrackLayoutFor(0)
	var body strings.Builder
	y := svgPad + svgRow
	widest := l.Tail + 24
	text := func(x, y int, fill, anchor, s string) {
		body.WriteString("<text x=\"" + strconv.Itoa(x) + "\" y=\"" + strconv.Itoa(y) + "\" fill=\"" + fill + "\"")
		if anchor != "" {
			body.WriteString(" text-anchor=\"" + anchor + "\"")
		}
		body.WriteString(">" + svgEscape(s) + "</text>\n")
		widest = max(widest, (x-svgPad)/svgCell+Cells(s))
	}
	px := func(cells int) int { return svgPad + cells*svgCell }
	text(px(0), y, svgText, "", t.Title)
	y += svgRow
	for _, p := range t.Projects {
		y += svgRow / 2
		head := p.Name
		if p.Note != "" {
			head += " · " + p.Note
		}
		text(px(0), y, svgText, "", head)
		y += svgRow
		if len(p.Rows) > 0 {
			for _, c := range l.Cols {
				text(px(c.Mid), y, svgDim, "middle", c.Heading)
			}
			y += svgRow
		}
		for _, r := range p.Rows {
			text(px(l.Who), y, svgText, "", r.Who)
			text(px(l.Name), y, svgText, "", r.Name)
			cy := y - 4
			first, last := l.Cols[0], l.Cols[len(l.Cols)-1]
			body.WriteString("<line x1=\"" + strconv.Itoa(px(first.Mid)) + "\" y1=\"" + strconv.Itoa(cy) + "\" x2=\"" + strconv.Itoa(px(last.Mid)) +
				"\" y2=\"" + strconv.Itoa(cy) + "\" stroke=\"" + svgLine + "\" stroke-width=\"2\"/>\n")
			for i, c := range l.Cols {
				if r.At[i] {
					body.WriteString("<circle cx=\"" + strconv.Itoa(px(c.Mid)) + "\" cy=\"" + strconv.Itoa(cy) + "\" r=\"6\" fill=\"" + svgAccent + "\"/>\n")
					continue
				}
				body.WriteString("<circle cx=\"" + strconv.Itoa(px(c.Mid)) + "\" cy=\"" + strconv.Itoa(cy) + "\" r=\"3\" fill=\"" + svgBg + "\" stroke=\"" + svgDim + "\" stroke-width=\"1.5\"/>\n")
			}
			x := l.Tail
			if r.Mark != "" {
				text(px(x), y, svgAmber, "", r.Mark)
				x += Cells(r.Mark)
			}
			if rest := r.Tail()[len(r.Mark):]; rest != "" {
				text(px(x), y, svgDim, "", rest)
			}
			y += svgRow
		}
		if p.More > 0 {
			text(px(l.Name), y, svgDim, "", "and "+strconv.Itoa(p.More)+" more not drawn")
			y += svgRow
		}
	}
	if t.Hidden > 0 {
		y += svgRow / 2
		text(px(0), y, svgDim, "", "and "+strconv.Itoa(t.Hidden)+" more projects not drawn")
		y += svgRow
	}
	y += svgRow / 2
	for _, s := range TrackLegend {
		text(px(0), y, svgDim, "", s)
		y += svgRow
	}
	text(px(0), y, svgDim, "", TrackFooter)
	w, h := px(widest)+svgPad, y+svgPad
	var out strings.Builder
	out.WriteString("<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"" + strconv.Itoa(w) + "\" height=\"" + strconv.Itoa(h) +
		"\" viewBox=\"0 0 " + strconv.Itoa(w) + " " + strconv.Itoa(h) + "\" font-family=\"" + svgFontCSS + "\" font-size=\"13\">\n")
	out.WriteString("<rect x=\"0\" y=\"0\" width=\"" + strconv.Itoa(w) + "\" height=\"" + strconv.Itoa(h) + "\" rx=\"12\" fill=\"" + svgBg + "\"/>\n")
	out.WriteString(body.String())
	out.WriteString("</svg>\n")
	return []byte(out.String())
}

func svgEscape(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if r == ' ' && space {
			b.WriteRune(0xA0)
			continue
		}
		space = r == ' '
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"':
			b.WriteString("&quot;")
		case r == '\'':
			b.WriteString("&apos;")
		case r == utf8.RuneError, r < 0x20, r >= 0x7F && r <= 0x9F, r >= 0xD800 && r <= 0xDFFF, r == 0xFFFE, r == 0xFFFF:
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
