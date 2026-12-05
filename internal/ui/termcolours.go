package ui

import (
	"math"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/charmbracelet/lipgloss"
)

// The terminal's own colours (task "look"). The idea in plain words: when the
// Theme is the terminal one and there is no kitty theme file, Arbor asks the
// terminal once at startup "what are your text and background colours?"
// (termask.go) and builds its palette from the answer, so the list sits on the
// same background as the agent pane beside it. When the terminal does not
// answer, Arbor paints no background at all.

// TermColours is what the terminal said about its colours, each "#rrggbb",
// "" for one it did not say.
type TermColours struct {
	FG, BG string
}

// termQuery is the question: OSC 10 (text colour), OSC 11 (background), then
// DA1 (primary device attributes). Every terminal and tmux answer DA1 at once,
// and answers come back in the order asked, so its answer says that everything
// before it has been answered (or never will be). The numbered colours (OSC 4)
// are not asked: tmux 3.6 passes that question on to the outer terminal and
// holds every later answer, DA1 too, until it replies, which a terminal that
// ignores OSC 4 never does.
func termQuery() []byte {
	return []byte("\x1b]10;?\x1b\\\x1b]11;?\x1b\\\x1b[c")
}

// ParseTermReplies reads the terminal's answers out of the bytes that came
// back. done is true once the DA1 answer has come. typed is every byte that
// was not part of an answer (keys the owner typed meanwhile), in order. cut is
// an answer the bytes end in the middle of (the time ran out while it came),
// "" when there is none; it is never handed on as typed keys. A lone Esc at the
// very end counts as cut while DA1 has not come (it may start an answer) and as
// a typed key once it has.
func ParseTermReplies(b []byte) (tc TermColours, done bool, typed []byte, cut string) {
	for i := 0; i < len(b); {
		if b[i] != 0x1b || i+1 >= len(b) {
			if b[i] == 0x1b && !done {
				return tc, done, typed, "\x1b"
			}
			typed = append(typed, b[i])
			i++
			continue
		}
		switch b[i+1] {
		case ']': // OSC: always an answer, never a key
			body, end := oscBody(b[i+2:])
			if end < 0 {
				return tc, done, typed, string(b[i:])
			}
			tc.take(body)
			i += 2 + end
		case '[': // CSI: the DA1 answer, or a key such as an arrow
			n := csiLen(b[i:])
			if n == 0 {
				if i+2 < len(b) && b[i+2] == '?' {
					return tc, done, typed, string(b[i:]) // a DA1 answer cut off
				}
				return tc, done, append(typed, b[i:]...), ""
			}
			seq := b[i : i+n]
			if len(seq) > 3 && seq[2] == '?' && seq[n-1] == 'c' {
				done = true
			} else {
				typed = append(typed, seq...)
			}
			i += n
		default: // Esc then a key (Alt), or a lone Esc
			typed = append(typed, b[i])
			i++
		}
	}
	return tc, done, typed, ""
}

// oscBody finds the end of an OSC body (after "ESC ]"): BEL, ESC \ or the
// 8-bit ST. It returns the body and how many bytes the body and its end take,
// or end -1 when the end has not come yet.
func oscBody(b []byte) (body string, end int) {
	for j := 0; j < len(b); j++ {
		switch b[j] {
		case 0x07, 0x9c:
			return string(b[:j]), j + 1
		case 0x1b:
			if j+1 < len(b) && b[j+1] == '\\' {
				return string(b[:j]), j + 2
			}
			if j+1 < len(b) {
				return string(b[:j]), j // a new sequence: this one had no end
			}
			return "", -1
		}
	}
	return "", -1
}

// csiLen is the length of the CSI sequence at the start of b ("ESC [", the
// parameter and intermediate bytes, the final byte), 0 when it is not complete.
func csiLen(b []byte) int {
	for j := 2; j < len(b); j++ {
		c := b[j]
		if c >= 0x40 && c <= 0x7e {
			return j + 1
		}
		if c < 0x20 || c > 0x7e {
			return 0 // not a CSI sequence after all
		}
	}
	return 0
}

// take stores one OSC answer: "10;<colour>" or "11;<colour>". Anything else
// is ignored.
func (tc *TermColours) take(body string) {
	num, rest, ok := strings.Cut(body, ";")
	if !ok {
		return
	}
	c, ok := parseTermColour(rest)
	if !ok {
		return
	}
	switch num {
	case "10":
		tc.FG = c
	case "11":
		tc.BG = c
	}
}

// parseTermColour reads a colour as terminals write it: "rgb:R/G/B" or
// "rgba:R/G/B/A" with 1 to 4 hex digits each, or "#" with 1 to 4 hex digits
// for each of the three. It gives "#rrggbb".
func parseTermColour(s string) (string, bool) {
	var parts []string
	switch {
	case strings.HasPrefix(s, "rgb:"):
		parts = strings.Split(s[4:], "/")
		if len(parts) != 3 {
			return "", false
		}
	case strings.HasPrefix(s, "rgba:"):
		parts = strings.Split(s[5:], "/")
		if len(parts) != 4 {
			return "", false
		}
		parts = parts[:3]
	case strings.HasPrefix(s, "#"):
		h := s[1:]
		if len(h) == 0 || len(h)%3 != 0 || len(h) > 12 {
			return "", false
		}
		w := len(h) / 3
		parts = []string{h[:w], h[w : 2*w], h[2*w:]}
	default:
		return "", false
	}
	var c rgb
	for k, p := range parts {
		if len(p) < 1 || len(p) > 4 {
			return "", false
		}
		v, err := strconv.ParseUint(p, 16, 16)
		if err != nil {
			return "", false
		}
		c[k] = math.Round(float64(v) * 255 / float64(uint64(1)<<(4*len(p))-1))
	}
	return string(c.color()), true
}

// NoBackgroundPalette is the look when the terminal did not say its colours:
// no background anywhere (the terminal's own shows through), the terminal's
// own text colour, and the terminal's numbered colours, which its theme keeps
// readable on its background. Dim is a mid grey from the fixed 256-colour
// ramp, readable on black and on white alike. The selected row has no colour
// of its own (Selected is ""): it is drawn in reverse video (rowLook), which is
// plain to see on dark and light terminals alike.
var NoBackgroundPalette = Palette{
	BG:       "",
	Border:   "8",
	Text:     "",
	Dim:      "244",
	Accent:   "3",
	Needs:    "9",
	Working:  "4",
	Selected: "",
	Done:     "2",
	Killed:   "1",
}

// TerminalPalette is the palette built from the terminal's answer. With no
// background in it, it is NoBackgroundPalette. Otherwise the answer is read
// as a kitty theme with only a background and a text colour would be
// (KittyPalette): the quiet slots (border, dim, selected row) are worked out
// from the two, and Arbor's own accents are made readable on that background,
// dark or light. A missing text colour is taken as near black on a light
// background and near white on a dark one.
func TerminalPalette(tc TermColours) Palette {
	bg, ok := parseHex(tc.BG)
	if !ok {
		return NoBackgroundPalette
	}
	conf := map[string]string{"background": tc.BG, "foreground": tc.FG}
	if _, ok := parseHex(tc.FG); !ok {
		conf["foreground"] = "#e8e8e8"
		if bg.luminance() > 0.5 {
			conf["foreground"] = "#1c1c1c"
		}
	}
	return KittyPalette(conf)
}

// termColours is what the terminal said when Arbor asked at startup; nil
// when Arbor did not ask.
var termColours atomic.Pointer[TermColours]

// SetTerminalColours keeps the terminal's answer for TerminalColours and
// records that the terminal was asked.
func SetTerminalColours(tc TermColours) { termColours.Store(&tc) }

// ForgetTerminalColours makes it as if the terminal was never asked (tests).
func ForgetTerminalColours() { termColours.Store(nil) }

// TerminalColours is the answer kept by SetTerminalColours. asked is false
// when the terminal was not asked in this run.
func TerminalColours() (tc TermColours, asked bool) {
	if p := termColours.Load(); p != nil {
		return *p, true
	}
	return TermColours{}, false
}

// TmuxColour is a palette colour as tmux writes it in a style: "#rrggbb" as it
// is, a numbered colour as "colourN", none ("") as "default".
func TmuxColour(c lipgloss.Color) string {
	s := string(c)
	if s == "" {
		return "default"
	}
	if _, err := strconv.Atoi(s); err == nil {
		return "colour" + s
	}
	return s
}
