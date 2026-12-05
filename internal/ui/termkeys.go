package ui

import (
	"io"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
)

// TermAskTimeout is the longest Arbor waits for the answer at startup.
const TermAskTimeout = 500 * time.Millisecond

// TermAnswer is how the question went.
type TermAnswer struct {
	Colours  TermColours
	Typed    []byte // keys typed while Arbor was listening, in order
	Cut      string // an answer the time ran out in the middle of ("" none)
	Asked    bool   // the question was written to the terminal
	Finished bool   // every answer came (the DA1 answer arrived in time)
}

// askOver writes the question to w and collects what read gives back until
// the DA1 answer comes or timeout passes. read waits at most the time it is
// given and returns nil when nothing came. When the time runs out in the
// middle of an answer, it reads on for at most cutGrace to let that answer
// finish, so its tail is not left to arrive as keys.
func askOver(w io.Writer, read func(time.Duration) ([]byte, error), timeout time.Duration) TermAnswer {
	if _, err := w.Write(termQuery()); err != nil {
		return TermAnswer{}
	}
	deadline := time.Now().Add(timeout)
	grace := deadline.Add(cutGrace)
	var got []byte
	for {
		_, done, _, cut := ParseTermReplies(got)
		if done {
			break
		}
		end := deadline
		if cut != "" {
			end = grace
		}
		left := time.Until(end)
		if left <= 0 {
			break
		}
		chunk, err := read(left)
		if err != nil {
			break
		}
		got = append(got, chunk...)
	}
	tc, done, typed, cut := ParseTermReplies(got)
	return TermAnswer{Colours: tc, Typed: typed, Cut: cut, Asked: true, Finished: done}
}

// cutGrace is how much longer askOver waits for an answer it has the start of.
const cutGrace = 100 * time.Millisecond

// csiKeys are the key sequences TypedKeys knows besides plain keys.
var csiKeys = map[string]tea.KeyType{
	"\x1b[A": tea.KeyUp, "\x1b[B": tea.KeyDown, "\x1b[C": tea.KeyRight, "\x1b[D": tea.KeyLeft,
	"\x1bOA": tea.KeyUp, "\x1bOB": tea.KeyDown, "\x1bOC": tea.KeyRight, "\x1bOD": tea.KeyLeft,
	"\x1b[H": tea.KeyHome, "\x1bOH": tea.KeyHome, "\x1b[1~": tea.KeyHome, "\x1b[7~": tea.KeyHome,
	"\x1b[F": tea.KeyEnd, "\x1bOF": tea.KeyEnd, "\x1b[4~": tea.KeyEnd, "\x1b[8~": tea.KeyEnd,
	"\x1b[5~": tea.KeyPgUp, "\x1b[6~": tea.KeyPgDown, "\x1b[3~": tea.KeyDelete,
	"\x1b[2~": tea.KeyInsert, "\x1b[Z": tea.KeyShiftTab,
}

// TypedKeys turns the keys typed while Arbor was asking (TermAnswer.Typed)
// into the key messages bubbletea would have made of them, one per key, so
// they can be sent to the program in order: letters and other characters,
// Enter, Tab, Backspace, Ctrl keys, Esc, Alt with a key, the arrows, Home,
// End, Page Up and Down, Delete, Insert and Shift-Tab. A sequence it does not
// know is left out.
func TypedKeys(b []byte) []tea.Msg {
	var out []tea.Msg
	for len(b) > 0 {
		c := b[0]
		switch {
		case c == 0x1b && len(b) == 1:
			out = append(out, tea.KeyMsg{Type: tea.KeyEscape})
			b = b[1:]
		case c == 0x1b && (b[1] == '[' || b[1] == 'O'):
			n := csiLen(b)
			if b[1] == 'O' {
				n = min(3, len(b))
			}
			if n == 0 {
				return out // cut off: nothing more can be made of it
			}
			if k, ok := csiKeys[string(b[:n])]; ok {
				out = append(out, tea.KeyMsg{Type: k})
			}
			b = b[n:]
		case c == 0x1b:
			k, w := plainKey(b[1:])
			if k.Type != tea.KeyRunes || k.Runes != nil {
				k.Alt = true
				out = append(out, tea.KeyMsg(k))
			}
			b = b[1+w:]
		default:
			k, w := plainKey(b)
			if w == 0 {
				return out
			}
			if k.Type != tea.KeyRunes || k.Runes != nil {
				out = append(out, tea.KeyMsg(k))
			}
			b = b[w:]
		}
	}
	return out
}

// plainKey is the one key at the start of b: a control key (their key types
// are their byte values in bubbletea), a space or a character. A byte that is
// not valid UTF-8 gives an empty key that is skipped.
func plainKey(b []byte) (tea.Key, int) {
	if len(b) == 0 {
		return tea.Key{}, 0
	}
	if b[0] < 0x20 || b[0] == 0x7f {
		return tea.Key{Type: tea.KeyType(b[0])}, 1
	}
	r, w := utf8.DecodeRune(b)
	if r == utf8.RuneError {
		return tea.Key{Type: tea.KeyRunes}, w
	}
	if r == ' ' {
		return tea.Key{Type: tea.KeySpace, Runes: []rune{' '}}, w
	}
	return tea.Key{Type: tea.KeyRunes, Runes: []rune{r}}, w
}
