package gitwork

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const hiddenMark = "\u200b"

type span struct{ start, end int }

var closingWords = []string{"resolves", "resolved", "resolve", "closes", "closed", "close", "fixes", "fixed", "fix"}

func DefuseGitHubText(text string) string {
	var marks []int
	pos := 0
	for _, f := range certainFences(text) {
		marks = appendMarks(marks, text, pos, f.start, true)
		pos = f.end
	}
	marks = appendMarks(marks, text, pos, len(text), true)
	return insertMarks(text, marks)
}

func DefuseCommitText(text string) string {
	return insertMarks(text, appendMarks(nil, text, 0, len(text), false))
}

func insertMarks(text string, marks []int) string {
	sort.Ints(marks)
	var out strings.Builder
	out.Grow(len(text) + len(marks)*len(hiddenMark))
	last, prev := 0, -1
	for _, p := range marks {
		if p == prev {
			continue
		}
		prev = p
		out.WriteString(text[last:p])
		out.WriteString(hiddenMark)
		last = p
	}
	out.WriteString(text[last:])
	return out.String()
}

func DefuseGitHubTextWithin(text string, limit int) string {
	cut := limit
	for {
		in := text
		if utf8.RuneCountInString(in) > cut {
			in = string([]rune(in)[:cut])
		}
		out := DefuseGitHubText(in)
		over := utf8.RuneCountInString(out) - limit
		if over <= 0 || cut <= 0 {
			return out
		}
		cut -= over
		if cut < 0 {
			cut = 0
		}
	}
}

func appendMarks(marks []int, text string, from, to int, markup bool) []int {
	add := func(p int) {
		if p <= to && !strings.HasPrefix(text[p:], hiddenMark) {
			marks = append(marks, p)
		}
	}
	for i := from; i < to; i++ {
		c := text[i]
		var next byte
		if i+1 < to {
			next = text[i+1]
		}
		switch {
		case c == '@':
			if isAlnum(next) && !wordBefore(text, i) && !isEmail(text, i, to) {
				add(i + 1)
			}
		case c == '#':
			if isDigit(next) {
				add(i + 1)
			}
		case c == '-':
			if isDigit(next) && i >= 2 && strings.EqualFold(text[i-2:i], "gh") && !wordBefore(text, i-2) {
				add(i + 1)
			}
		case c == '&':
			if markup && (next == '#' || isLetter(next)) {
				add(i + 1)
			}
		case c == '\\':
			if markup && isASCIIPunct(next) {
				add(i + 2)
			}
		case isLetter(c) && !wordBefore(text, i):
			if n := closingWordAt(text[i:to]); n > 0 && (markup || closingURLFollows(text[i+n:to])) {
				add(i + 1)
			}
		}
	}
	return marks
}

func closingWordAt(s string) int {
	for _, w := range closingWords {
		if n := foldedPrefix(s, w); n > 0 && (n == len(s) || !isAlnum(s[n])) {
			return n
		}
	}
	return 0
}

func closingURLFollows(rest string) bool {
	rest = strings.TrimPrefix(rest, ":")
	rest = strings.TrimLeftFunc(rest, isOpener)
	if linkAt(rest) {
		return true
	}
	if k := strings.Index(rest, "]("); k >= 0 && !strings.ContainsAny(rest[:k], "\r\n") {
		return linkAt(strings.TrimLeftFunc(rest[k+2:], isOpener))
	}
	return false
}

func isOpener(r rune) bool {
	return unicode.IsSpace(r) || r == '<' || r == '(' || r == '['
}

func linkAt(s string) bool {
	if end := strings.IndexFunc(s, unicode.IsSpace); end >= 0 {
		s = s[:end]
	}
	s = strings.ToLower(s)
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		return false
	}
	return strings.Contains(s, "/issues/") || strings.Contains(s, "/pull/")
}

func foldedPrefix(s, w string) int {
	const longS = "\xc5\xbf"
	j := 0
	for k := 0; k < len(w); k++ {
		switch {
		case j < len(s) && (s[j]|0x20) == w[k]:
			j++
		case w[k] == 's' && strings.HasPrefix(s[j:], longS):
			j += len(longS)
		default:
			return 0
		}
	}
	return j
}

func isEmail(text string, at, to int) bool {
	if at == 0 || strings.IndexByte("._%+-", text[at-1]) < 0 {
		return false
	}
	alnum := false
	for k := at - 1; k >= 0 && (isAlnum(text[k]) || strings.IndexByte("._%+-", text[k]) >= 0); k-- {
		if isAlnum(text[k]) {
			alnum = true
			break
		}
	}
	if !alnum {
		return false
	}
	labels := 0
	for j := at + 1; ; {
		n := 0
		for j+n < to && (isAlnum(text[j+n]) || text[j+n] == '-') {
			n++
		}
		if n == 0 {
			break
		}
		labels++
		j += n
		if j+1 < to && text[j] == '.' && isAlnum(text[j+1]) {
			j++
			continue
		}
		break
	}
	return labels >= 2
}

func certainFences(text string) []span {
	htmlAt := firstHTMLBlockOpener(text)
	var out []span
	prevBlank, poisoned := true, false
	for i := 0; i < len(text); {
		stop, end := lineEnd(text, i)
		line := text[i:stop]
		if htmlAt >= 0 && htmlAt < i {
			poisoned = true
		}
		if !poisoned && prevBlank {
			if c, n, ok := fenceOpener(line); ok {
				if closeAt, ok := fenceClose(text, end, c, n); ok {
					out = append(out, span{i, closeAt})
					i, prevBlank = closeAt, false
					continue
				}
			}
		}
		if fenceLike(line) {
			poisoned = true
		}
		prevBlank = isBlank(line)
		i = end
	}
	return out
}

func lineEnd(text string, i int) (stop, next int) {
	k := strings.IndexAny(text[i:], "\r\n")
	if k < 0 {
		return len(text), len(text)
	}
	stop = i + k
	if text[stop] == '\r' && stop+1 < len(text) && text[stop+1] == '\n' {
		return stop, stop + 2
	}
	return stop, stop + 1
}

func markRun(s string, c byte) int {
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	return n
}

func fenceOpener(line string) (byte, int, bool) {
	if line == "" || (line[0] != '`' && line[0] != '~') {
		return 0, 0, false
	}
	c := line[0]
	n := markRun(line, c)
	if n < 3 || (c == '`' && strings.IndexByte(line[n:], '`') >= 0) {
		return 0, 0, false
	}
	return c, n, true
}

func fenceClose(text string, from int, c byte, n int) (int, bool) {
	for j := from; j < len(text); {
		stop, end := lineEnd(text, j)
		line := text[j:stop]
		rest := strings.TrimLeft(line, " \t")
		if m := markRun(rest, c); m >= 3 {
			if len(rest) == len(line) && m >= n && strings.Trim(rest[m:], " ") == "" {
				return end, true
			}
			return 0, false
		}
		j = end
	}
	return 0, false
}

func fenceLike(line string) bool {
	rest := strings.TrimLeft(line, " \t")
	return strings.HasPrefix(rest, "```") || strings.HasPrefix(rest, "~~~")
}

func isBlank(line string) bool {
	return strings.Trim(line, " \t") == ""
}

func firstHTMLBlockOpener(text string) int {
	for i := 0; i < len(text); i++ {
		if text[i] != '<' || i+1 >= len(text) {
			continue
		}
		rest := text[i+1:]
		switch {
		case rest[0] == '?':
			return i
		case rest[0] == '!':
			if strings.HasPrefix(rest, "!--") || (len(rest) >= 8 && strings.EqualFold(rest[:8], "![cdata[")) || (len(rest) > 1 && isLetter(rest[1])) {
				return i
			}
		default:
			for _, tag := range []string{"pre", "script", "style", "textarea"} {
				if len(rest) >= len(tag) && strings.EqualFold(rest[:len(tag)], tag) {
					return i
				}
			}
		}
	}
	return -1
}

func wordBefore(text string, i int) bool {
	return i > 0 && isAlnum(text[i-1])
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isLetter(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

func isAlnum(c byte) bool { return isLetter(c) || isDigit(c) }

func isASCIIPunct(c byte) bool {
	return (c >= '!' && c <= '/') || (c >= ':' && c <= '@') || (c >= '[' && c <= '\x60') || (c >= '{' && c <= '~')
}
