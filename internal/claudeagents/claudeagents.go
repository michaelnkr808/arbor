// Package claudeagents reads Claude Code's own agent files (the ones in
// ~/.claude/agents and <repo>/.claude/agents) so Arbor can show them.
//
// The idea in plain words: Claude Code lets you describe a helper agent in a
// small markdown file, with a header between --- lines (name, description,
// model and so on) and the agent's instructions below. Arbor only looks. This
// package opens those files read-only, reads the header carefully, and hands
// back what it found. A file with a broken header does not stop the rest: it
// comes back with a Problem that says what is wrong. Nothing here writes,
// creates, moves or deletes a file.
package claudeagents

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Limits, so a huge or odd file cannot slow Arbor down.
const (
	maxFileBytes  = 64 * 1024 // only this much of a file is read
	maxFiles      = 200       // per folder
	maxBodyLines  = 6         // lines of the instructions shown
	maxValueRunes = 400       // one header value is cut here
)

// Folder is one folder to list agent files from.
type Folder struct {
	Dir    string
	InRepo bool // a project folder (<repo>/.claude/agents), not the user's own
}

// Field is one header line: a key and its value in plain text.
type Field struct {
	Key   string
	Value string
}

// Agent is one agent file.
type Agent struct {
	File   string // file name, such as "worker.md"
	Path   string // full path, for opening in an editor
	InRepo bool
	// Name is the header's name, or the file name without .md.
	Name string
	// Fields are the header lines in file order.
	Fields []Field
	// Body holds the first few non-empty lines of the instructions.
	Body []string
	// Problem says why the header could not be read. Fields is empty then.
	Problem string
}

// Value returns the header value for a key, and whether the key is there.
func (a Agent) Value(key string) (string, bool) {
	for _, f := range a.Fields {
		if f.Key == key {
			return f.Value, true
		}
	}
	return "", false
}

// Load lists the *.md files in each folder, in folder order and then file name
// order. A folder that is missing or can't be read gives no agents.
func Load(folders ...Folder) []Agent {
	var out []Agent
	for _, f := range folders {
		entries, err := os.ReadDir(f.Dir) // sorted by name
		if err != nil {
			continue
		}
		count := 0
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			path := filepath.Join(f.Dir, e.Name())
			// Stat follows a symlink, so a linked regular file counts. A folder,
			// a pipe or a device does not (opening a pipe would hang).
			if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
				continue
			}
			if count++; count > maxFiles {
				break
			}
			out = append(out, loadOne(path, e.Name(), f.InRepo))
		}
	}
	return out
}

// loadOne reads one file. It never fails: a bad file is an Agent with a Problem.
func loadOne(path, file string, inRepo bool) Agent {
	a := Agent{File: file, Path: path, InRepo: inRepo, Name: strings.TrimSuffix(file, ".md")}
	text, err := readHead(path)
	if err != nil {
		a.Problem = "could not read the file: " + err.Error()
		return a
	}
	fields, body, err := ParseFrontmatter(text)
	if err != nil {
		a.Problem = err.Error()
		return a
	}
	a.Fields = fields
	if name, ok := a.Value("name"); ok && name != "" {
		a.Name = name
	}
	for _, line := range strings.Split(body, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			a.Body = append(a.Body, line)
		}
		if len(a.Body) == maxBodyLines {
			break
		}
	}
	return a
}

// readHead reads at most maxFileBytes of the file.
func readHead(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes))
	return string(data), err
}

// keyLine is a header line that starts a new key: no indent, then key: value.
var keyLine = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_-]*):(?:[ \t]+(.*))?$`)

// ParseFrontmatter reads the header between the two --- lines and returns its
// fields in file order, and the text after it. It understands the shapes
// Claude Code's agent files use: key: value, quoted values, values continued
// on indented lines, "- item" lists and | or > blocks. It is not a full YAML
// parser; anything it can't make sense of is an error with a plain reason.
func ParseFrontmatter(text string) (fields []Field, body string, err error) {
	h, err := readHeader(text)
	if err != nil {
		return nil, "", err
	}
	for _, f := range h.fields {
		fields = append(fields, Field{Key: f.key, Value: clip(f.value, maxValueRunes)})
	}
	return fields, h.body, nil
}

func DeclaredName(text string) (string, error) {
	h, err := readHeader(text)
	if errors.Is(err, errNoHeader) && !dashesOpen(text) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if h.endIndented {
		return "", errors.New("the --- line that ends its header is indented")
	}
	name := ""
	for _, f := range h.fields {
		if f.open {
			return "", fmt.Errorf("%s: a bracket is opened but never closed", f.key)
		}
		if f.key == "name" {
			if name, err = plainName(f.pieces); err != nil {
				return "", err
			}
		}
	}
	return name, nil
}

func dashesOpen(text string) bool {
	text = strings.TrimPrefix(text, byteOrderMark)
	return strings.HasPrefix(text, "---") && !strings.HasPrefix(text, "----")
}

func plainName(pieces []string) (string, error) {
	for len(pieces) > 1 && withoutComment(pieces[0]) == "" {
		pieces = pieces[1:]
	}
	first := withoutComment(pieces[0])
	switch first {
	case "", "~", "null", "Null", "NULL":
		return "", nil
	}
	if strings.ContainsAny(first[:1], "&*!@%[{`") || first[0] == '"' && strings.Contains(strings.Join(pieces, " "), "\\") {
		return "", errors.New("its name is written in a way Arbor doesn't read")
	}
	value, err := joinValue(pieces)
	return strings.TrimSpace(value), err
}

const byteOrderMark = "\xef\xbb\xbf"

var errNoHeader = errors.New("no --- header at the top of the file")

type headerField struct {
	key, value string
	pieces     []string
	open       bool
}

type header struct {
	fields      []headerField
	body        string
	endIndented bool
}

func readHeader(text string) (header, error) {
	text = strings.TrimPrefix(text, byteOrderMark)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return header{}, errNoHeader
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return header{}, errors.New("the header is missing its closing --- line")
	}
	h := header{body: strings.Join(lines[end+1:], "\n"), endIndented: !strings.HasPrefix(lines[end], "---")}
	seen := map[string]bool{}
	for i := 1; i < end; i++ {
		raw := lines[i]
		line := strings.TrimRight(raw, " \t")
		switch {
		case strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#"):
			continue
		case strings.HasPrefix(line, "\t"):
			return header{}, fmt.Errorf("line %d is indented with a tab (YAML wants spaces)", i+1)
		case strings.HasPrefix(line, " ") || strings.HasPrefix(line, "-"):
			// A continuation of the key above, or a list item.
			if len(h.fields) == 0 {
				return header{}, fmt.Errorf("line %d is indented but no key comes before it", i+1)
			}
			last := &h.fields[len(h.fields)-1]
			last.pieces = append(last.pieces, strings.TrimSpace(line))
			continue
		}
		m := keyLine.FindStringSubmatch(line)
		if m == nil {
			return header{}, fmt.Errorf("line %d is not \"key: value\": %s", i+1, clip(line, 40))
		}
		if seen[m[1]] {
			return header{}, fmt.Errorf("the key %q appears twice", m[1])
		}
		seen[m[1]] = true
		f := headerField{key: m[1], pieces: []string{strings.TrimSpace(m[2])}}
		if strings.HasPrefix(f.pieces[0], "[") || strings.HasPrefix(f.pieces[0], "{") {
			more, closed := untilClosed(f.pieces[0], lines[i+1:end])
			if f.open = !closed; closed {
				f.pieces = append(f.pieces, more...)
				i += len(more)
			}
		}
		h.fields = append(h.fields, f)
	}
	for i, f := range h.fields {
		value, err := joinValue(f.pieces)
		if err != nil {
			return header{}, fmt.Errorf("%s: %w", f.key, err)
		}
		h.fields[i].value = value
	}
	return h, nil
}

func untilClosed(first string, lines []string) (more []string, closed bool) {
	depth := openBrackets(first)
	for _, line := range lines {
		if depth <= 0 {
			break
		}
		more = append(more, strings.TrimSpace(line))
		depth += openBrackets(line)
	}
	return more, depth <= 0
}

func openBrackets(text string) int {
	depth := 0
	unquoted(withoutComment(text), func(_ int, c byte) bool {
		switch c {
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		}
		return true
	})
	return depth
}

func withoutComment(text string) string {
	text = strings.TrimSpace(text)
	unquoted(text, func(i int, c byte) bool {
		if c != '#' || i > 0 && text[i-1] != ' ' && text[i-1] != '\t' {
			return true
		}
		text = strings.TrimSpace(text[:i])
		return false
	})
	return text
}

func unquoted(text string, each func(i int, c byte) bool) {
	for i := 0; i < len(text); i++ {
		if (text[i] == '"' || text[i] == '\'') && (i == 0 || strings.IndexByte(" \t[{,", text[i-1]) >= 0) {
			if n := quoteEnd(text[i:]); n > 0 {
				i += n
				continue
			}
		}
		if !each(i, text[i]) {
			return
		}
	}
}

func quoteEnd(text string) int {
	for i := 1; i < len(text); i++ {
		switch {
		case text[0] == '"' && text[i] == '\\', text[0] == '\'' && strings.HasPrefix(text[i:], "''"):
			i++
		case text[i] == text[0]:
			return i
		}
	}
	return -1
}

var blockStart = regexp.MustCompile(`^[|>][+-]?[1-9]?[+-]?$`)

// joinValue turns the pieces of one value into one line of text.
func joinValue(pieces []string) (string, error) {
	first := withoutComment(pieces[0])
	// A block (| or >): the indented lines are the text.
	if blockStart.MatchString(first) {
		return strings.Join(pieces[1:], " "), nil
	}
	if first != "" && (first[0] == '"' || first[0] == '\'') {
		quote := first[:1]
		all := withoutComment(strings.Join(pieces, " ")) // a quoted value may run over several lines
		if len(all) < 2 || !strings.HasSuffix(all, quote) {
			return "", errors.New("a quote is opened but never closed")
		}
		inner := all[1 : len(all)-1]
		if quote == `"` {
			inner = strings.NewReplacer(`\"`, `"`, `\n`, " ", `\\`, `\`).Replace(inner)
		} else {
			inner = strings.ReplaceAll(inner, "''", "'")
		}
		return inner, nil
	}
	var rest []string
	for _, p := range pieces[1:] {
		if p = withoutComment(p); p != "" {
			rest = append(rest, p)
		}
	}
	if len(rest) == 0 {
		return first, nil
	}
	// A list ("- a", "- b") becomes "a, b"; other continued text is joined.
	var items []string
	if first != "" {
		items = append(items, first)
	}
	for _, r := range rest {
		items = append(items, strings.TrimSpace(strings.TrimPrefix(r, "- ")))
	}
	if strings.HasPrefix(rest[0], "-") {
		return strings.Join(items, ", "), nil
	}
	return strings.Join(items, " "), nil
}

// clip cuts text to n runes and makes it one line.
func clip(text string, n int) string {
	text = strings.Join(strings.Fields(text), " ")
	r := []rune(text)
	if len(r) <= n {
		return text
	}
	return string(r[:n-1]) + "…"
}
