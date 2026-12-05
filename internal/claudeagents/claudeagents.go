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
	text = strings.TrimPrefix(text, "\xef\xbb\xbf") // a byte-order mark some editors add
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return nil, "", errors.New("no --- header at the top of the file")
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, "", errors.New("the header is missing its closing --- line")
	}
	body = strings.Join(lines[end+1:], "\n")

	var parts [][]string // for each field, the raw value pieces
	seen := map[string]bool{}
	for i := 1; i < end; i++ {
		raw := lines[i]
		line := strings.TrimRight(raw, " \t")
		switch {
		case strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#"):
			continue
		case strings.HasPrefix(line, "\t"):
			return nil, "", fmt.Errorf("line %d is indented with a tab (YAML wants spaces)", i+1)
		case strings.HasPrefix(line, " ") || strings.HasPrefix(line, "-"):
			// A continuation of the key above, or a list item.
			if len(fields) == 0 {
				return nil, "", fmt.Errorf("line %d is indented but no key comes before it", i+1)
			}
			parts[len(parts)-1] = append(parts[len(parts)-1], strings.TrimSpace(line))
			continue
		}
		m := keyLine.FindStringSubmatch(line)
		if m == nil {
			return nil, "", fmt.Errorf("line %d is not \"key: value\": %s", i+1, clip(line, 40))
		}
		if seen[m[1]] {
			return nil, "", fmt.Errorf("the key %q appears twice", m[1])
		}
		seen[m[1]] = true
		fields = append(fields, Field{Key: m[1]})
		parts = append(parts, []string{strings.TrimSpace(m[2])})
	}
	for i := range fields {
		value, err := joinValue(parts[i])
		if err != nil {
			return nil, "", fmt.Errorf("%s: %w", fields[i].Key, err)
		}
		fields[i].Value = clip(value, maxValueRunes)
	}
	return fields, body, nil
}

// joinValue turns the pieces of one value into one line of text.
func joinValue(pieces []string) (string, error) {
	first := pieces[0]
	rest := pieces[1:]
	// A block (| or >): the indented lines are the text.
	if first == "|" || first == ">" || first == "|-" || first == ">-" || first == "|+" || first == ">+" {
		return strings.Join(rest, " "), nil
	}
	if first != "" && (first[0] == '"' || first[0] == '\'') {
		quote := first[:1]
		all := strings.Join(pieces, " ") // a quoted value may run over several lines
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
