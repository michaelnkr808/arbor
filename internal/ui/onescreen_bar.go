package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// This file is the one screen's bottom line.
//
// The idea in plain words: one line under the two panes says how many agents
// need you, then the three to five keys that work on the row you are standing
// on, then ": more". It is built from the one key table (KeyDef.Bar), so a key
// named here is a key that works there; the every-key test presses each one.

// oneBarMaxKeys is the most keys the bottom line names between the count and
// ": more" (three to five).
const oneBarMaxKeys = 5

// OneBar is what the bottom line is built from.
type OneBar struct {
	Ctx   string // the hint context of the row under the cursor (HintAgents*)
	Needs int    // how many agents need you
	// Shown is the hint for putting the shown agent back ("Esc hides"), the
	// zero Hint while nothing is shown.
	Shown Hint
	// Parts, when not nil, are the keys of an overlay or of the node view (Esc
	// closes first), used in place of the shown agent's Esc and the row's own
	// keys.
	Parts []Hint
	// Findable ends a line with Parts (the inbox's) with "? keys" and
	// "~ home" too, as the list's line always is.
	Findable bool
	// NoMore leaves out the closing ": more": ":" is a typed letter there (the
	// Settings search box).
	NoMore    bool
	Width     int
	MaxKeys   int
	MoreFirst bool
}

// needsText is the count that starts the line.
func needsText(n int) string {
	if n <= 0 {
		return "none need you"
	}
	return needYou(n)
}

// OneBarParts lists the keys of the line, in order, without the count and
// without ": more". W comes first (only while someone needs you), then the
// shown agent's Esc, then the row's own keys in table order.
func OneBarParts(b OneBar) []Hint {
	var parts []Hint
	if b.Needs > 0 {
		for _, k := range KeyTable {
			if h := k.Bar["*"]; h != "" && len(k.Keys) == 1 && k.Keys[0] == "W" {
				parts = append(parts, NewHint(h))
			}
		}
	}
	if b.Parts != nil {
		parts = append(parts, b.Parts...)
		return parts[:min(len(parts), max(b.MaxKeys, oneBarMaxKeys))]
	}
	if b.Shown.Key != "" {
		parts = append(parts, b.Shown)
	}
	for _, k := range KeyTable {
		if h := k.Bar[b.Ctx]; h != "" && !hasHint(parts, h) { // W may be there already
			parts = append(parts, NewHint(h))
		}
	}
	return parts[:min(len(parts), oneBarMaxKeys)]
}

// hasHint reports whether parts already hold the fragment h.
func hasHint(parts []Hint, h string) bool {
	for _, p := range parts {
		if p.Text() == NewHint(h).Text() {
			return true
		}
	}
	return false
}

// oneBarMore is the closing hint (": more"), from the ":" row.
func oneBarMore() Hint {
	for _, k := range KeyTable {
		if h := k.Bar["*"]; h != "" && k.View == KeyAll && len(k.Keys) == 1 && k.Keys[0] == ":" {
			return NewHint(h)
		}
	}
	return NewHint(": more")
}

// oneBarSep is the gap between two parts of the line (the mockup's gap).
const oneBarSep = "   "

// hintTexts spells out hints for measuring and for the tests.
func hintTexts(hints []Hint) []string {
	texts := make([]string, len(hints))
	for i, h := range hints {
		texts[i] = h.Text()
	}
	return texts
}

// oneBarTails are the ways the list's line can end before ": more", longest
// first: "? keys" and "~ home" (from the rows whose Bar has them for every
// context), then "~ home" alone, then nothing. They are how a newcomer finds
// the key list and Home from any row, so only a very narrow line drops them.
func oneBarTails() [][]Hint {
	var help, home Hint
	for _, k := range KeyTable {
		if h := k.Bar["*"]; h != "" && len(k.Keys) == 1 {
			switch k.Keys[0] {
			case "?":
				help = NewHint(h)
			case "~":
				home = NewHint(h)
			}
		}
	}
	var full, short []Hint
	for _, h := range []Hint{help, home} {
		if h.Key != "" {
			full = append(full, h)
		}
	}
	if home.Key != "" {
		short = []Hint{home}
	}
	return [][]Hint{full, short, nil}
}

// oneBarFit chooses what fits in width columns. ": more" always stays. On
// the list (no Parts) the line also ends with "? keys" and "~ home". What
// goes first when it does not fit: keys from the end, down to two; then
// "none need you" (a count above zero always stays); then "? keys", then
// "~ home"; then the last keys.
func oneBarFit(b OneBar) (needs string, parts, tail []Hint, more Hint) {
	needs, more = needsText(b.Needs), oneBarMore()
	all := OneBarParts(b)
	tails := [][]Hint{nil}
	if b.Parts == nil || b.Findable {
		tails = oneBarTails()
	}
	keep := func(n int) []Hint { return oneBarKeep(all, n) }
	withMore := !b.NoMore
	fits := func(withNeeds bool, n int, tail []Hint) bool {
		segs := hintTexts(keep(n))
		if withNeeds {
			segs = append([]string{needs}, segs...)
		}
		segs = append(segs, hintTexts(tail)...)
		if withMore {
			segs = append(segs, more.Text())
		}
		return ansi.StringWidth(" "+strings.Join(segs, oneBarSep)) <= b.Width
	}
	shown := func(withNeeds bool) string {
		if withNeeds {
			return needs
		}
		return ""
	}
	two := min(2, len(all))
	counts := []bool{true} // a count above zero always stays
	if b.Needs <= 0 {
		counts = []bool{true, false} // "none need you" is given up before the tail
	}
	full, short := tails[0], tails[min(1, len(tails)-1)]
	if b.MoreFirst && withMore && !fits(counts[0], len(all), nil) {
		withMore = false
		for _, withNeeds := range counts {
			if fits(withNeeds, len(all), nil) {
				return shown(withNeeds), keep(len(all)), nil, Hint{}
			}
		}
		withMore = true
	}
	// Each phase is a tail and the fewest keys it may keep, tried in order:
	// both tail hints and at least two keys, then "~ home" alone with two keys,
	// then "~ home" with fewer keys (Home is worth more than the second key),
	// and last no tail at all.
	type phase struct {
		tail []Hint
		lo   int
	}
	phases := []phase{{full, two}, {short, two}, {short, 0}, {nil, 0}}
	for _, p := range phases {
		for _, withNeeds := range counts {
			for n := len(all); n >= p.lo; n-- {
				if fits(withNeeds, n, p.tail) {
					return shown(withNeeds), keep(n), p.tail, more
				}
			}
		}
	}
	return shown(b.Needs > 0), nil, nil, more
}

// oneBarKeep is n of the keys, in their order: the ones at the end go first,
// except "c" (start an agent), which goes last of all, since it is how
// someone new gets going (on a project heading it outlasts "e edit brief"
// and the fold), and "w", which on a project heading pauses the whole
// project, or brings a paused one back (named there with :close and
// :restart): a key that stops or starts agents is never hidden while it
// works.
func oneBarKeep(all []Hint, n int) []Hint {
	if n >= len(all) {
		return all
	}
	drop := len(all) - n
	gone := make([]bool, len(all))
	for pass := 0; pass < 2 && drop > 0; pass++ {
		for i := len(all) - 1; i >= 0 && drop > 0; i-- {
			if !gone[i] && (all[i].Key == "c" || all[i].Key == "w") == (pass == 1) {
				gone[i] = true
				drop--
			}
		}
	}
	out := make([]Hint, 0, n)
	for i, h := range all {
		if !gone[i] {
			out = append(out, h)
		}
	}
	return out
}

// RenderOneBar draws the bottom line: the count in the needs-you colour, each
// key in the accent colour and what it does dim.
func RenderOneBar(b OneBar) string {
	needs, parts, tail, more := oneBarFit(b)
	needStyle := ThemeOn(ThemeDim)
	if b.Needs > 0 {
		needStyle = ThemeOn(ThemeNeeds)
	}
	var segs []string
	if needs != "" {
		segs = append(segs, needStyle.Render(needs))
	}
	segs = append(segs, hintFrags(parts)...)
	segs = append(segs, hintFrags(tail)...)
	if !b.NoMore && more.Key != "" {
		segs = append(segs, hintFrag(more))
	}
	line := " " + joinSegments(segs)
	return line + strings.Repeat(" ", max(0, b.Width-ansi.StringWidth(line)))
}

// RenderOneAmber draws a lasting warning in the accent (amber) colour in the
// bottom line's place, with ": more" kept so the palette stays in sight.
func RenderOneAmber(text string, width int) string {
	line := ansi.Truncate(" "+strings.ReplaceAll(text, "\n", " ")+oneBarSep+oneBarMore().Text(), width, "…")
	pad := strings.Repeat(" ", max(0, width-ansi.StringWidth(line)))
	return ThemeOn(ThemeAccent).Render(line) + pad
}

// RenderOneNote draws a one-off message (a notice, a question, a typed prompt)
// in the bottom line's place.
func RenderOneNote(text string, width int) string {
	// A typed prompt carries its own colour codes (the text box's cursor), so
	// the text is cut, not cleaned.
	text = ansi.Truncate(" "+strings.ReplaceAll(text, "\n", " "), width, "…")
	return text + strings.Repeat(" ", max(0, width-ansi.StringWidth(text)))
}
