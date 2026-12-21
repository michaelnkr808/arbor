package convsearch

import (
	"errors"
	"strings"
	"unicode"
)

type Query struct {
	terms []term
}

type term struct {
	runes []rune
	words [][]byte
}

var ErrEmptyQuery = errors.New("type a word or phrase to look for")

const (
	maxTerms     = 16
	maxTermRunes = 200
)

func ParseQuery(s string) (Query, error) {
	var q Query
	var raw []string
	for {
		s = strings.TrimLeftFunc(s, unicode.IsSpace)
		if s == "" {
			break
		}
		if s[0] == '"' {
			s = s[1:]
			end := strings.IndexByte(s, '"')
			if end < 0 {
				end = len(s)
			}
			raw = append(raw, s[:end])
			s = s[min(end+1, len(s)):]
			continue
		}
		end := strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '"' })
		if end < 0 {
			end = len(s)
		}
		raw = append(raw, s[:end])
		s = s[end:]
	}
	for _, r := range raw {
		t, ok := newTerm(r)
		if !ok {
			continue
		}
		if len([]rune(string(t.runes))) > maxTermRunes {
			return Query{}, errors.New("a word or phrase is too long to look for")
		}
		q.terms = append(q.terms, t)
	}
	if len(q.terms) == 0 {
		return Query{}, ErrEmptyQuery
	}
	if len(q.terms) > maxTerms {
		return Query{}, errors.New("too many words; look for at most 16")
	}
	return q, nil
}

func newTerm(s string) (term, bool) {
	fields := strings.Fields(lowerRunesString(cleanText(s)))
	if len(fields) == 0 {
		return term{}, false
	}
	t := term{runes: []rune(strings.Join(fields, " "))}
	for _, f := range fields {
		if !quickWord(f) {

			t.words = nil
			return t, true
		}
		t.words = append(t.words, []byte(f))
	}
	return t, true
}

func quickWord(w string) bool {
	for i := 0; i < len(w); i++ {
		c := w[i]
		if c < 0x20 || c >= 0x7f || strings.IndexByte("\"\\<>&/", c) >= 0 {
			return false
		}
	}
	return true
}

func lowerRunesString(s string) string {
	return string(lowerRunes([]rune(s)))
}

func lowerRunes(rs []rune) []rune {
	out := make([]rune, len(rs))
	for i, r := range rs {
		out[i] = unicode.ToLower(r)
	}
	return out
}

var lowerTable = func() (t [256]byte) {
	for i := range t {
		t[i] = byte(i)
		if i >= 'A' && i <= 'Z' {
			t[i] = byte(i) + 'a' - 'A'
		}
	}
	return t
}()

func lowerASCII(buf, src []byte) []byte {
	if cap(buf) < len(src) {
		buf = make([]byte, len(src), len(src)+len(src)/2)
	}
	buf = buf[:len(src)]
	for i, c := range src {
		buf[i] = lowerTable[c]
	}
	return buf
}

type span struct{ start, end int }

func (q Query) match(low []rune) ([]span, bool) {
	spans := make([]span, 0, len(q.terms))
	for _, t := range q.terms {
		at := indexRunes(low, t.runes, 0)
		if at < 0 {
			return nil, false
		}
		spans = append(spans, span{at, at + len(t.runes)})
	}
	return spans, true
}

func (q Query) all(low []rune) []span {
	var out []span
	for _, t := range q.terms {
		for from := 0; ; {
			at := indexRunes(low, t.runes, from)
			if at < 0 {
				break
			}
			out = append(out, span{at, at + len(t.runes)})
			from = at + max(1, len(t.runes))
		}
	}
	return out
}

func indexRunes(hay, needle []rune, from int) int {
	if len(needle) == 0 {
		return -1
	}
	for i := from; i+len(needle) <= len(hay); i++ {
		if hay[i] != needle[0] {
			continue
		}
		j := 1
		for j < len(needle) && hay[i+j] == needle[j] {
			j++
		}
		if j == len(needle) {
			return i
		}
	}
	return -1
}
