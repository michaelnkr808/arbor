package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// This file reads commands.json, the person's own palette commands
// (docs/reference/your-commands.md).
//
// The idea in plain words: a person can give Arbor's ":" palette words of
// their own, each running a script of theirs on the agent under the cursor.
// They are written in one file in Arbor's home, by the person, by hand.
// Arbor only ever reads it: nothing in Arbor writes, creates or repairs it,
// and no other file can add a command (never a project folder, a worktree or
// anything a cloned repository brings), so a stranger's code never becomes a
// palette word. The file's shape is a promise (version 1): fields may be
// added, never renamed or removed.

// commandsFile is the name of the commands file in the Arbor home.
const commandsFile = "commands.json"

// CommandsVersion is the newest version of commands.json this Arbor reads.
const CommandsVersion = 1

const (
	// MaxCommandName is the longest name a command may have.
	MaxCommandName = 24
	// DefaultCommandTimeout and MaxCommandTimeout bound timeout_seconds.
	DefaultCommandTimeout = 60 * time.Second
	MaxCommandTimeout     = 3600 * time.Second
	// maxCommandsFile is the most of commands.json Arbor reads: the file is
	// read again each time the palette opens, so it stays small.
	maxCommandsFile = 16 << 10
)

// commandName is what a name may be: lowercase letters, digits and dashes.
var commandName = regexp.MustCompile(`^[a-z0-9-]+$`)

// OwnCommand is one of the person's palette commands, as Arbor will use it.
type OwnCommand struct {
	Name  string // the palette word
	About string // one line shown in the palette
	Run   string // the text handed to sh -c
	// Confirm asks y/n before the command runs.
	Confirm bool
	// Timeout is how long one run may take before its process group is ended.
	Timeout time.Duration
	// NeedsAgent says it runs on the agent under the cursor (in its folder);
	// false runs it for the project the cursor is in, in the project's folder.
	NeedsAgent bool
}

// CommandsConfig is what commands.json says, as Arbor will use it.
type CommandsConfig struct {
	// Path is the file's path, whether or not it exists.
	Path string
	// Commands are the usable commands, in the file's order. Empty when the
	// file is missing or not used.
	Commands []OwnCommand
	// Problem is what Arbor refused, in one line that says what is wrong and
	// where, "" when nothing was. A broken file is not used at all; a name
	// that is one of Arbor's own leaves only that command out.
	Problem string
}

// CommandsPath is where commands.json is (or would be).
func (w *Workspace) CommandsPath() string { return filepath.Join(w.home, commandsFile) }

// commandEntry is one entry as the file has it. The pointers tell a field
// left out from one given empty.
type commandEntry struct {
	Name       *string `json:"name"`
	About      *string `json:"about"`
	Run        *string `json:"run"`
	Confirm    *bool   `json:"confirm"`
	Timeout    *int    `json:"timeout_seconds"`
	NeedsAgent *bool   `json:"needs_agent"`
}

// LoadCommands reads commands.json. builtin names the Arbor palette command
// a word clashes with ("" for none): the caller says what clashes (a name,
// another spelling, or the start of either). A command of such a name is left
// out. A missing file is no commands and no problem. It never writes anything.
func (w *Workspace) LoadCommands(builtin func(word string) string) CommandsConfig {
	cfg := CommandsConfig{Path: w.CommandsPath()}
	data, problem := readOwnFile(cfg.Path)
	if problem != "" || data == nil {
		cfg.Problem = problem
		return cfg
	}
	cmds, problem := parseCommands(data, builtin)
	cfg.Commands, cfg.Problem = cmds, problem
	return cfg
}

// readOwnFile reads commands.json: one open file is checked and read, so
// nothing can be swapped in between. A link is refused by that same open
// (O_NOFOLLOW), so the file can't live in a worktree or anywhere else an
// agent writes; so is a file someone else could have written (not the
// person's, or writable by the group or everyone). nil data and "" is a
// missing file.
func readOwnFile(path string) ([]byte, string) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ""
	}
	where := commandsFile + " (" + path + ")"
	if errors.Is(err, syscall.ELOOP) {
		return nil, where + " is a link; Arbor only reads a real file here, so your commands are not used"
	}
	if err != nil {
		return nil, where + " can't be read: " + err.Error()
	}
	defer f.Close()
	fi, err := f.Stat()
	switch {
	case err != nil:
		return nil, where + " can't be read: " + err.Error()
	case !fi.Mode().IsRegular():
		return nil, where + " is not a plain file, so your commands are not used"
	}
	if uid, ok := fileOwner(fi); !ok || uid != currentUser() {
		return nil, where + " is not your own file, so your commands are not used (it must belong to you)"
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Sprintf("%s can be changed by others (mode %04o), so your commands are not used: chmod go-w it", where, fi.Mode().Perm())
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCommandsFile+1))
	if err != nil {
		return nil, where + " can't be read: " + err.Error()
	}
	if len(data) > maxCommandsFile {
		return nil, fmt.Sprintf("%s is larger than %d KiB, so your commands are not used", where, maxCommandsFile>>10)
	}
	return data, ""
}

// parseCommands reads the file's text. A file that is not what version 1
// promises is not used at all, with one problem that says what and where;
// names that are Arbor's own are left out, with one problem naming them.
func parseCommands(data []byte, builtin func(string) string) ([]OwnCommand, string) {
	broken := func(why string) ([]OwnCommand, string) {
		return nil, commandsFile + ": " + why + ", so your commands are not used"
	}
	var doc struct {
		Version  *json.RawMessage `json:"version"`
		Commands *json.RawMessage `json:"commands"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return broken("not valid JSON" + jsonWhere(data, err))
	}
	if doc.Version == nil {
		return broken("\"version\": 1 is missing")
	}
	var version int
	if err := json.Unmarshal(*doc.Version, &version); err != nil || version < 1 {
		return broken("\"version\" must be a whole number, 1")
	}
	if version > CommandsVersion {
		return nil, fmt.Sprintf("%s is version %d, newer than this Arbor knows (%d), so your commands are not used", commandsFile, version, CommandsVersion)
	}
	if doc.Commands == nil {
		return broken("\"commands\" is missing")
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(*doc.Commands, &entries); err != nil || entries == nil { // nil: "commands": null
		return broken("\"commands\" must be a list")
	}
	var out []OwnCommand
	var clash []string
	seen := map[string]bool{}
	for i, raw := range entries {
		at := fmt.Sprintf("command %d", i+1)
		var e commandEntry
		if err := json.Unmarshal(raw, &e); err != nil {
			return broken(at + " is not an object of the documented fields (" + plainJSONError(err) + ")")
		}
		if e.Name == nil || *e.Name == "" {
			return broken(at + " has no name")
		}
		name := *e.Name
		at = fmt.Sprintf("command %d (%q)", i+1, name)
		if len(name) > MaxCommandName || !commandName.MatchString(name) {
			return broken(fmt.Sprintf("%s: a name is lowercase letters, digits and dashes, at most %d characters", at, MaxCommandName))
		}
		if seen[name] {
			return broken(at + " is named twice")
		}
		seen[name] = true
		if e.Run == nil || strings.TrimSpace(*e.Run) == "" {
			return broken(at + " has nothing to run (\"run\")")
		}
		c := OwnCommand{Name: name, Run: *e.Run, Timeout: DefaultCommandTimeout, NeedsAgent: true}
		if e.About != nil {
			c.About = strings.Join(strings.Fields(*e.About), " ")
		}
		if e.Confirm != nil {
			c.Confirm = *e.Confirm
		}
		if e.NeedsAgent != nil {
			c.NeedsAgent = *e.NeedsAgent
		}
		if e.Timeout != nil {
			s := *e.Timeout
			if s < 1 || s > int(MaxCommandTimeout/time.Second) { // compared before multiplying, which could overflow
				return broken(fmt.Sprintf("%s: timeout_seconds must be from 1 to %d", at, int(MaxCommandTimeout/time.Second)))
			}
			c.Timeout = time.Duration(s) * time.Second
		}
		if b := builtinOf(builtin, name); b != "" {
			if b == name {
				clash = append(clash, name)
			} else {
				clash = append(clash, name+" (start of "+b+")")
			}
			continue
		}
		out = append(out, c)
	}
	if len(clash) > 0 {
		words := strings.Join(clash, ", ")
		if len(clash) == 1 {
			return out, commandsFile + ": " + words + " is Arbor's own command or the start of one, so yours of that name is left out"
		}
		return out, commandsFile + ": " + words + " are Arbor's own commands or the start of one of them, so yours of those names are left out"
	}
	return out, ""
}

// builtinOf is builtin(name), "" when there is no builtin to ask.
func builtinOf(builtin func(string) string, name string) string {
	if builtin == nil {
		return ""
	}
	return builtin(name)
}

// jsonWhere is " at line N: why" for a JSON error.
func jsonWhere(data []byte, err error) string {
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	off := int64(-1)
	switch {
	case errors.As(err, &syn):
		off = syn.Offset
	case errors.As(err, &typ):
		off = typ.Offset
	}
	if off < 0 {
		return " (" + plainJSONError(err) + ")"
	}
	line := 1 + bytes.Count(data[:min(int(off), len(data))], []byte("\n"))
	return fmt.Sprintf(" at line %d (%s)", line, plainJSONError(err))
}

// plainJSONError is the error without Go's package words.
func plainJSONError(err error) string {
	return strings.TrimPrefix(err.Error(), "json: ")
}

// AppendOutput adds one line to today's log, as Append does, and under it a
// person's command's output as a code block, in the same single append. The
// caller has cut the output to size and hidden what looks like a key; this
// only keeps it from breaking out of its block (a fence longer than any run
// of backticks in it).
func (w *Workspace) AppendOutput(projectName, text, output string) error {
	now := w.now()
	var b strings.Builder
	fmt.Fprintf(&b, "- %s · %s · %s\n", now.Format("15:04"), oneLine(projectName), oneLine(text))
	if output = strings.TrimRight(output, "\n"); output != "" {
		fence := strings.Repeat("`", max(3, longestRun(output, '`')+1))
		b.WriteString("\n    " + fence + "\n")
		for _, l := range strings.Split(output, "\n") {
			b.WriteString("    " + l + "\n")
		}
		b.WriteString("    " + fence + "\n\n")
	}
	return appendLine(filepath.Join(w.logDir(), now.Format(DayLayout)+".md"), b.String())
}

// longestRun is the longest run of c in s.
func longestRun(s string, c byte) int {
	best, n := 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			n++
			best = max(best, n)
		} else {
			n = 0
		}
	}
	return best
}
