package flagwords

import (
	"fmt"
	"regexp"
	"strings"
)

const MaxText = 2000

var EnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Split splits text into words the way a shell would (single quotes,
// double quotes, a backslash before the next character), without running one.
// A word that starts with an unquoted ~ or ~/ has the home folder put in, since
// no shell does it. An empty text gives no words.
func Split(text, home string) ([]string, error) {
	if len(text) > MaxText {
		return nil, fmt.Errorf("the extra flags are too long (at most %d characters)", MaxText)
	}
	var words []string
	var cur strings.Builder
	inWord, tilde := false, false
	eqTilde := -1 // where an unquoted ~ follows "--flag=" or "NAME=" in the word, -1 for none
	flush := func() {
		if !inWord {
			return
		}
		w := cur.String()
		if tilde && home != "" && (w == "~" || strings.HasPrefix(w, "~/")) {
			w = home + w[1:]
		}
		if eqTilde >= 0 && home != "" && (w[eqTilde:] == "~" || strings.HasPrefix(w[eqTilde:], "~/")) {
			w = w[:eqTilde] + home + w[eqTilde+1:]
		}
		words = append(words, w)
		cur.Reset()
		inWord, tilde, eqTilde = false, false, -1
	}
	rs := []rune(text)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == ' ' || c == '\t':
			flush()
		case c == '\n' || c == '\r' || c == 0:
			return nil, fmt.Errorf("the extra flags must be on one line")
		case c == '\'':
			if !inWord {
				inWord = true
			}
			j := i + 1
			for j < len(rs) && rs[j] != '\'' {
				cur.WriteRune(rs[j])
				j++
			}
			if j >= len(rs) {
				return nil, fmt.Errorf("a quote ' is not closed")
			}
			i = j
		case c == '"':
			if !inWord {
				inWord = true
			}
			j := i + 1
			for ; j < len(rs) && rs[j] != '"'; j++ {
				if rs[j] == '\\' && j+1 < len(rs) && (rs[j+1] == '"' || rs[j+1] == '\\') {
					j++
				}
				cur.WriteRune(rs[j])
			}
			if j >= len(rs) {
				return nil, fmt.Errorf("a quote \" is not closed")
			}
			i = j
		case c == '\\':
			if i+1 >= len(rs) {
				return nil, fmt.Errorf("the text ends with a backslash")
			}
			i++
			if !inWord {
				inWord = true
			}
			cur.WriteRune(rs[i])
		default:
			if !inWord {
				inWord, tilde = true, c == '~'
			} else if s := cur.String(); c == '~' && strings.HasSuffix(s, "=") && eqTilde < 0 &&
				(strings.HasPrefix(s, "--") || EnvName.MatchString(strings.TrimSuffix(s, "="))) {
				eqTilde = len(s)
			}
			cur.WriteRune(c)
		}
	}
	flush()
	return words, nil
}

// Join is the words written so Split gives them back: a word with
// anything but plain characters is put in single quotes. It is the form the
// flags are saved and shown in.
func Join(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = quote(w)
	}
	return strings.Join(out, " ")
}

func quote(w string) string {
	if w != "" && strings.Trim(w, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_@%+=:,./-") == "" {
		return w
	}
	return "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
}

func IsEnv(w string) bool {
	return w != "" && !strings.HasPrefix(w, "-") && strings.Contains(w, "=")
}
