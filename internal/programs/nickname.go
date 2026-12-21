package programs

import (
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

const MaxNickname = 8

var nicknameNames = map[string]map[string]bool{
	"claude": {"opus": true, "sonnet": true, "haiku": true, "fable": true},
	"gpt":    {"luna": true, "astra": true, "terra": true, "sol": true},
	"gemini": {"hydrogen": true, "pro": true},
	"grok":   {},
}

var nicknameFillers = map[string]bool{"latest": true, "preview": true, "exp": true, "experimental": true, "default": true, "high": true, "low": true, "medium": true}

func ModelNickname(id string) string {
	own := strings.TrimSpace(id)
	if i := strings.LastIndex(own, "/"); i >= 0 {
		own = own[i+1:]
	}
	if i := strings.IndexAny(own, "[("); i >= 0 {
		own = strings.TrimSpace(own[:i])
	}
	words := strings.FieldsFunc(strings.ToLower(own), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.')
	})
	family, version, name, unknown := "", "", "", false
	for _, w := range words {
		w = strings.Trim(w, ".")
		switch {
		case w == "" || nicknameFillers[w]:
		case nicknameNames[w] != nil && family == "":
			family = w
		case isVersionWord(w):
			if version == "" {
				version = w
			}
		case name == "" && isKnownName(w):
			name = w
		default:
			unknown = true
		}
	}
	switch {
	case unknown || family == "" && name == "":
		if own == "" || strings.EqualFold(own, "default") {
			return ""
		}
		return clipNickname(own)
	case name != "":
		return name
	case version != "" && utf8.RuneCountInString(family+"-"+version) <= MaxNickname:
		return family + "-" + version
	}
	return family
}

func isKnownName(w string) bool {
	for _, names := range nicknameNames {
		if names[w] {
			return true
		}
	}
	return false
}

func isVersionWord(w string) bool {
	for _, r := range w {
		if !(r >= '0' && r <= '9' || r == '.') {
			return false
		}
	}
	return true
}

var nicknameCells = func() *runewidth.Condition {
	c := runewidth.NewCondition()
	c.EastAsianWidth = true
	return c
}()

func clipNickname(w string) string {
	if nicknameCells.StringWidth(w) <= MaxNickname {
		return w
	}
	cut := "…"
	room := MaxNickname - nicknameCells.StringWidth(cut)
	out := ""
	for _, r := range w {
		if nicknameCells.StringWidth(out+string(r)) > room {
			break
		}
		out += string(r)
	}
	return out + cut
}
