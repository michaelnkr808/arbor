package pipeline

import (
	"strconv"
	"strings"
)

func TextSVG(lines []string) []byte {
	widest := 0
	for _, l := range lines {
		widest = max(widest, Cells(l))
	}
	w := svgPad*2 + widest*svgCell
	h := svgPad*2 + len(lines)*svgRow
	var out strings.Builder
	out.WriteString("<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"" + strconv.Itoa(w) + "\" height=\"" + strconv.Itoa(h) +
		"\" viewBox=\"0 0 " + strconv.Itoa(w) + " " + strconv.Itoa(h) + "\" font-family=\"" + svgFontCSS + "\" font-size=\"13\">\n")
	out.WriteString("<rect x=\"0\" y=\"0\" width=\"" + strconv.Itoa(w) + "\" height=\"" + strconv.Itoa(h) + "\" rx=\"12\" fill=\"" + svgBg + "\"/>\n")
	for i, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		y := svgPad + (i+1)*svgRow - svgRow/4
		out.WriteString("<text x=\"" + strconv.Itoa(svgPad) + "\" y=\"" + strconv.Itoa(y) + "\" fill=\"" + svgText + "\" textLength=\"" +
			strconv.Itoa(Cells(l)*svgCell) + "\" lengthAdjust=\"spacingAndGlyphs\">" + svgEscape(l) + "</text>\n")
	}
	out.WriteString("</svg>\n")
	return []byte(out.String())
}
