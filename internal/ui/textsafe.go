package ui

import (
	"strings"
	"unicode"
)

// OneLine makes text from the model or a worker safe to put on one line of
// the screen: terminal escapes and bidi controls removed (SafeText), other
// invisible format characters (zero-width, direction marks, fillers, variation
// selectors) removed, and every run of whitespace, new lines included, turned
// into one space.
func OneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) ||
			unicode.Is(unicode.Variation_Selector, r) {
			return -1
		}
		return r
	}, SafeText(s))
	return strings.Join(strings.Fields(s), " ")
}

// SafeText removes characters that could attack the terminal or disguise
// text: control characters except newline and tab (this includes the escape
// character that starts clipboard-write and window-title sequences), and the
// bidirectional override and isolate characters (U+202A-U+202E,
// U+2066-U+2069) that can make text read in a different order than it is stored.
func SafeText(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case unicode.IsControl(r):
			return -1
		case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
}
