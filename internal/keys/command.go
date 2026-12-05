package keys

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// The custom outside checker's command line.
//
// The idea in plain words: the owner types one line in Settings, such as
// gemini -p "review this", and Arbor keeps it as its words. When the check
// runs, the first word is the program and the others are its arguments,
// exactly as kept: no shell ever reads the line, so a ; or a $( ) in it is
// just a character in an argument.

// SplitCommand splits a typed command line into its words. Words are
// separated by spaces; '...' keeps everything inside as it is; "..." keeps
// everything inside except that \" and \\ are a quote and a backslash; outside
// quotes a backslash keeps the next character. An unclosed quote, a control
// character or an empty line is refused. The first word must be a program
// name (found on PATH when the check runs) or a full path: a relative path
// would depend on the folder the check happens to run in.
func SplitCommand(line string) ([]string, error) {
	if strings.ContainsFunc(line, unicode.IsControl) {
		return nil, errors.New("use plain text on one line")
	}
	var words []string
	var cur strings.Builder
	inWord := false
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case c == ' ':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		case c == '\'':
			inWord = true
			end := indexRune(runes, i+1, '\'')
			if end < 0 {
				return nil, errors.New("a ' quote is not closed")
			}
			cur.WriteString(string(runes[i+1 : end]))
			i = end
		case c == '"':
			inWord = true
			closed := false
			for i++; i < len(runes); i++ {
				if runes[i] == '\\' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
					i++
					cur.WriteRune(runes[i])
					continue
				}
				if runes[i] == '"' {
					closed = true
					break
				}
				cur.WriteRune(runes[i])
			}
			if !closed {
				return nil, errors.New("a \" quote is not closed")
			}
		case c == '\\':
			inWord = true
			if i+1 < len(runes) {
				i++
				cur.WriteRune(runes[i])
			}
		default:
			inWord = true
			cur.WriteRune(c)
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	if len(words) == 0 {
		return nil, errors.New("the command is empty")
	}
	if err := CheckProgram(words[0]); err != nil {
		return nil, err
	}
	return words, nil
}

// CheckProgram checks the first word of a command line: a bare program name
// or a full path, never a relative path, never empty, never a flag.
func CheckProgram(word string) error {
	switch {
	case word == "":
		return errors.New("the program name is empty")
	case strings.HasPrefix(word, "-"):
		return errors.New("the first word must be the program, not a flag")
	case strings.ContainsRune(word, '/') && !filepath.IsAbs(word):
		return errors.New("give the program's name or its full path (starting with /)")
	}
	return nil
}

func indexRune(runes []rune, from int, r rune) int {
	for i := from; i < len(runes); i++ {
		if runes[i] == r {
			return i
		}
	}
	return -1
}

// JoinCommand writes the words back as one line SplitCommand reads the same:
// a word with a space, a quote, a backslash or nothing in it is put in '...'
// (a ' inside is closed, escaped and reopened, as a shell would read it).
func JoinCommand(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		if w != "" && !strings.ContainsAny(w, " '\"\\") {
			out[i] = w
			continue
		}
		out[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
	}
	return strings.Join(out, " ")
}

// secretWords count anywhere in a variable's name; secretParts only as a
// whole part between underscores, alone or plural (GITHUB_PAT, but not
// PATTERN or GIT_AUTHOR_NAME). SecretWordName applies them; the agents'
// extra flags use it too.
var (
	secretWords = []string{"KEY", "TOKEN", "SECRET", "PASSWORD"}
	secretParts = []string{"PAT", "AUTH", "CREDENTIAL", "PASSWD", "PRIVATE"}
	// secretNames are other variables that hand out access.
	secretNames = []string{"SSH_AUTH_SOCK", "GPG_AGENT_INFO", "GOOGLE_APPLICATION_CREDENTIALS"}
)

// SecretEnvName reports whether a variable may hold a secret or hand out
// access: a name with KEY, TOKEN, SECRET or PASSWORD in it, or PAT, AUTH,
// CREDENTIAL(S), PASSWD or PRIVATE as a part, SSH_AUTH_SOCK,
// GPG_AGENT_INFO, GOOGLE_APPLICATION_CREDENTIALS, any AWS_ variable, and the
// StrippedEnv names.
func SecretEnvName(name string) bool {
	upper := strings.ToUpper(name)
	if slices.Contains(secretNames, upper) || strings.HasPrefix(upper, "AWS_") || slices.Contains(StrippedEnv(), name) {
		return true
	}
	return SecretWordName(name)
}

// SecretWordName reports whether a variable's name says it holds a secret:
// KEY, TOKEN, SECRET or PASSWORD anywhere in it, or PAT, AUTH,
// CREDENTIAL(S), PASSWD or PRIVATE as a whole part between underscores
// (GITHUB_PAT, AWS_CREDENTIALS, but not PATTERN or GIT_AUTHOR_NAME). Case
// does not matter.
func SecretWordName(name string) bool {
	upper := strings.ToUpper(name)
	for _, w := range secretWords {
		if strings.Contains(upper, w) {
			return true
		}
	}
	for _, part := range strings.Split(upper, "_") {
		for _, s := range secretParts {
			if part == s || part == s+"S" {
				return true
			}
		}
	}
	return false
}

// CheckerEnviron is the custom checker's environment: this one without
// every SecretEnvName variable, except the names in allow (the Settings row
// "Checker may read"), which are passed on as they are. Never nil.
func CheckerEnviron(allow []string) []string {
	env := []string{}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if SecretEnvName(name) && !slices.Contains(allow, name) {
			continue
		}
		env = append(env, kv)
	}
	return env
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// SplitEnvNames reads the "Checker may read" row: variable names separated
// by spaces or commas, without repeats. A word that is not a variable name
// is refused.
func SplitEnvNames(line string) ([]string, error) {
	var out []string
	for _, w := range strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == ',' }) {
		if !envName.MatchString(w) {
			return nil, errors.New(w + " is not a variable name (letters, digits and _)")
		}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out, nil
}
