package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// This file is Arbor's logo, drawn at the top of Home.
//
// The idea in plain words: Home is the front door, so it carries the name in
// big chunky pixel letters, with a small tree graph (a root node with edges down to
// its children, the shape of agents branching from one another) to its left. The letters are a
// bitmap drawn two pixel rows to a text row with the half blocks ▀ ▄ █, so
// each pixel is square. A window too narrow for the mark loses it first, then
// the wordmark shrinks to two rows, and one too small even for that gets the
// plain word "arbor". The letters are the text colour and the tree is the
// accent (theme.go), so the logo follows the theme.

// logoLetters are the pixel letters of the wordmark: eight pixel rows each
// (two above the x-height for the b), '#' a lit pixel.
var logoLetters = map[rune][8]string{
	'a': {"......", "......", "######", "....##", "######", "##..##", "##..##", "######"},
	'r': {"......", "......", "##.###", "###.##", "##....", "##....", "##....", "##...."},
	'b': {"##....", "##....", "######", "##..##", "##..##", "##..##", "##..##", "######"},
	'o': {"......", "......", "######", "##..##", "##..##", "##..##", "##..##", "######"},
}

// logoTree is the tree graph beside the wordmark, four text rows: a root node
// (a round blob two rows tall), three edges, and three child nodes.
var logoTree = [4]string{
	"    ▄█▄    ",
	"    ▀█▀    ",
	"  ╱  │  ╲  ",
	"▄█▄ ▄█▄ ▄█▄",
}

// logoSmall is the two-row wordmark for a small window.
var logoSmall = [2]string{"▄▀█ █▀█ █▄▄ █▀█ █▀█", "█▀█ █▀▄ █▄█ █▄█ █▀▄"}

// LogoSize is which logo fits.
type LogoSize int

// The logo's sizes, biggest first.
const (
	LogoBig    LogoSize = iota // four rows of pixel letters with the tree mark
	LogoNoMark                 // the same letters without the mark
	LogoSmall                  // two rows
	LogoPlain                  // the word "arbor"
)

// logoGap is the columns between the mark and the letters.
const logoGap = 3

// logoWordWidth is the width of the pixel wordmark.
func logoWordWidth() int { return ansi.StringWidth(logoPixelRow("arbor", 0)) }

// logoBigWidth, logoNoMarkWidth and logoSmallWidth are the widths of the sizes.
func logoBigWidth() int    { return ansi.StringWidth(logoTree[0]) + logoGap + logoWordWidth() }
func logoNoMarkWidth() int { return logoWordWidth() }
func logoSmallWidth() int  { return ansi.StringWidth(logoSmall[0]) }

// LogoRows is how many rows a logo of that size takes.
func LogoRows(s LogoSize) int {
	switch s {
	case LogoBig, LogoNoMark:
		return 4
	case LogoSmall:
		return len(logoSmall)
	case LogoPlain:
		// one row
	}
	return 1
}

// LogoFits is the biggest logo that fits width columns, no bigger than most.
func LogoFits(width int, most LogoSize) LogoSize {
	switch {
	case most <= LogoBig && width >= logoBigWidth():
		return LogoBig
	case most <= LogoNoMark && width >= logoNoMarkWidth():
		return LogoNoMark
	case most <= LogoSmall && width >= logoSmallWidth():
		return LogoSmall
	}
	return LogoPlain
}

// logoPixelRow is text row i (0 to 3) of the word's pixel letters, one blank
// pixel column between letters.
func logoPixelRow(word string, i int) string {
	var b strings.Builder
	for n, r := range word {
		if n > 0 {
			b.WriteString(" ")
		}
		b.WriteString(halfRow(logoLetters[r][2*i], logoLetters[r][2*i+1]))
	}
	return b.String()
}

// halfRow draws two pixel rows (the top and the bottom) as one text row.
func halfRow(top, bottom string) string {
	var b strings.Builder
	for i := range top {
		t, u := top[i] == '#', bottom[i] == '#'
		switch {
		case t && u:
			b.WriteString("█")
		case t:
			b.WriteString("▀")
		case u:
			b.WriteString("▄")
		default:
			b.WriteString(" ")
		}
	}
	return b.String()
}

// RenderLogo draws the logo of that size, each row starting with indent
// spaces and padded to width.
func RenderLogo(s LogoSize, indent, width int) []string {
	pad := ThemeOn(ThemeText).Render(strings.Repeat(" ", indent))
	letters, tree := ThemeOn(ThemeText).Bold(true), ThemeOn(homeAccent())
	var out []string
	switch s {
	case LogoBig, LogoNoMark:
		for i := 0; i < 4; i++ {
			row := pad
			if s == LogoBig {
				row += tree.Render(logoTree[i]) + ThemeOn(ThemeText).Render(strings.Repeat(" ", logoGap))
			}
			out = append(out, ThemePad(row+letters.Render(logoPixelRow("arbor", i)), width, ""))
		}
	case LogoSmall:
		for i := range logoSmall {
			out = append(out, ThemePad(pad+letters.Render(logoSmall[i]), width, ""))
		}
	case LogoPlain:
		out = append(out, ThemePad(pad+letters.Render("arbor"), width, ""))
	}
	return out
}
