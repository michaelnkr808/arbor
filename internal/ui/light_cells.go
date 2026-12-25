package ui

import (
	"bytes"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

const frameStart = "\x1b[H"

var longestWrite atomic.Int64

func LongestWrite() time.Duration { return time.Duration(longestWrite.Swap(0)) }

func noteWrite(took time.Duration) {
	for {
		was := longestWrite.Load()
		if int64(took) <= was || longestWrite.CompareAndSwap(was, int64(took)) {
			return
		}
	}
}

type screenRows struct {
	rows []string
}

func (s *screenRows) forget() { s.rows = nil }

func (s *screenRows) shrink(b []byte) []byte {
	if !bytes.HasPrefix(b, []byte(frameStart)) {
		if changesScreen(b) {
			s.forget()
		}
		return b
	}
	text := string(b[len(frameStart):])
	end := strings.LastIndex(text, "\x1b[")
	if end < 0 || !strings.HasSuffix(text, "H") {
		s.forget()
		return b
	}
	last := text[end:]
	text = text[:end]
	if whole, first := strings.CutPrefix(text, "\r"); first {
		s.forget()
		text = whole
	}
	lines := strings.Split(text, "\n")
	was := s.rows
	s.rows = make([]string, len(lines))
	copy(s.rows, was)
	var out strings.Builder
	shrunk := false
	for i, line := range lines {
		if line == "" {
			continue
		}
		if i < len(lines)-1 {
			line = strings.TrimSuffix(line, "\r")
		}
		old := s.rows[i]
		s.rows[i] = line
		if patch, ok := recolour(old, line, i+1); ok {
			out.WriteString(patch)
			shrunk = true
			continue
		}
		out.WriteString(ansi.CursorPosition(1, i+1))
		out.WriteString(line)
	}
	if !shrunk {
		return b
	}
	out.WriteString(last)
	return []byte(out.String())
}

func changesScreen(b []byte) bool {
	for len(b) > 0 {
		switch {
		case bytes.HasPrefix(b, []byte("\x1b_G")), bytes.HasPrefix(b, []byte("\x1bPtmux;")):
			end := bytes.Index(b, []byte("\x1b\\"))
			for end > 0 && b[end-1] == 0x1b {
				next := bytes.Index(b[end+2:], []byte("\x1b\\"))
				if next < 0 {
					return true
				}
				end += 2 + next
			}
			if end < 0 {
				return true
			}
			b = b[end+2:]
		default:
			return true
		}
	}
	return false
}

func recolour(old, line string, row int) (string, bool) {
	if old == "" {
		return "", false
	}
	a, b := styledText{rest: old}, styledText{rest: line}
	var out strings.Builder
	col, open, drawn := 1, false, false
	var style look
	for {
		x, moreA, okA := a.next()
		y, moreB, okB := b.next()
		if !okA || !okB || moreA != moreB || x.text != y.text {
			return "", false
		}
		if !moreA {
			break
		}
		if x.wide == 0 {
			if x.style != y.style {
				return "", false
			}
			continue
		}
		if x.style == y.style {
			open = false
		} else {
			if !open {
				out.WriteString(ansi.CursorPosition(col, row))
			}
			out.WriteString(y.style.after(style, drawn))
			drawn = true
			out.WriteString(y.text)
			open, style = true, y.style
		}
		col += x.wide
	}
	if a.style != b.style {
		return "", false
	}
	if out.Len() > 0 {
		out.WriteString(b.style.after(look{}, false))
	}
	return out.String(), true
}

type look struct {
	fg, bg, more string
}

func (l look) with(seq string) look {
	params := strings.Split(seq[2:len(seq)-1], ";")
	for i := 0; i < len(params); i++ {
		p := params[i]
		n, err := strconv.Atoi(p)
		if err != nil && p != "" {
			l.more += ";" + p
			continue
		}
		size := 1
		if (n == 38 || n == 48) && i+1 < len(params) {
			switch params[i+1] {
			case "2":
				size = 5
			case "5":
				size = 3
			}
		}
		size = min(size, len(params)-i)
		whole := strings.Join(params[i:i+size], ";")
		i += size - 1
		switch {
		case n == 0:
			l = look{}
		case n >= 30 && n <= 38 || n >= 90 && n <= 97:
			l.fg = whole
		case n >= 40 && n <= 48 || n >= 100 && n <= 107:
			l.bg = whole
		case n == 39:
			l.fg = ""
		case n == 49:
			l.bg = ""
		default:
			l.more += ";" + whole
		}
	}
	return l
}

func (l look) after(was look, known bool) string {
	fresh := !known || l.more != was.more || l.fg == "" && was.fg != "" || l.bg == "" && was.bg != ""
	if !fresh && l == was {
		return ""
	}
	out := ""
	if fresh {
		out, was = "0"+l.more, look{}
	}
	if l.fg != was.fg {
		out += ";" + l.fg
	}
	if l.bg != was.bg {
		out += ";" + l.bg
	}
	return "\x1b[" + strings.TrimPrefix(out, ";") + "m"
}

type styledCell struct {
	text  string
	style look
	wide  int
}

type styledText struct {
	rest  string
	style look
}

func (s *styledText) next() (cell styledCell, more, ok bool) {
	for s.rest != "" {
		if s.rest[0] == 0x1b {
			seq, final, whole := csi(s.rest)
			if !whole {
				return styledCell{}, false, false
			}
			s.rest = s.rest[len(seq):]
			if final != 'm' {
				return styledCell{text: seq, style: s.style}, true, true
			}
			s.style = s.style.with(seq)
			continue
		}
		if c := s.rest[0]; c < 0x20 || c == 0x7f {
			return styledCell{}, false, false
		}
		if s.rest[0] < utf8.RuneSelf && (len(s.rest) == 1 || s.rest[1] < utf8.RuneSelf) {
			cell = styledCell{text: s.rest[:1], style: s.style, wide: 1}
			s.rest = s.rest[1:]
			return cell, true, true
		}
		seq, wide, n, _ := ansi.DecodeSequence(s.rest, ansi.NormalState, nil)
		if n <= 0 || wide <= 0 || utf8.RuneCountInString(seq) != 1 {
			return styledCell{}, false, false
		}
		s.rest = s.rest[n:]
		return styledCell{text: seq, style: s.style, wide: wide}, true, true
	}
	return styledCell{}, false, true
}

func csi(s string) (seq string, final byte, ok bool) {
	if len(s) < 3 || s[1] != '[' {
		return "", 0, false
	}
	for i := 2; i < len(s); i++ {
		if s[i] >= 0x40 && s[i] <= 0x7e {
			return s[:i+1], s[i], true
		}
	}
	return "", 0, false
}
