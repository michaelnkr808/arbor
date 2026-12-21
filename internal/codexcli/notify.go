package codexcli

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
)

// What Codex hands the command its notify setting names, and whether the
// person has such a setting of their own.
//
// The idea in plain words: Codex runs the program its notify setting names
// after each turn of the agent, with one more argument, a JSON object that
// says which conversation (thread) the turn was in. Arbor starts its Codex
// agents with its own command there, given for that one start on the command
// line (-c notify=[...]), so each agent tells Arbor its own conversation. The
// object also holds the person's messages and the agent's last answer: only
// the thread id is ever taken from it. A command-line setting would silence
// a notify setting of the person's own, so Arbor reads their config files
// (never writes them) to find it: one it can tell for certain (OwnNotify) its
// setting carries, any other it leaves alone and adds nothing.

// MaxTurnPayload is the longest turn payload TurnThread reads.
const MaxTurnPayload = 4 << 20

// turnComplete is the payload's type for a finished turn.
const turnComplete = "agent-turn-complete"

// threadIDShape is the shape of a Codex thread id: a UUID.
var threadIDShape = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ThreadIDShaped reports whether id is shaped like a Codex thread id.
func ThreadIDShaped(id string) bool { return threadIDShape.MatchString(id) }

// TurnThread is the thread id in a notify payload of a finished turn, or ok
// false: a payload longer than MaxTurnPayload, one that is not a JSON object
// of that type, or an id not shaped like Codex's.
func TurnThread(payload string) (id string, ok bool) {
	if len(payload) > MaxTurnPayload {
		return "", false
	}
	var p struct {
		Type   string `json:"type"`
		Thread string `json:"thread-id"`
	}
	if json.Unmarshal([]byte(payload), &p) != nil || p.Type != turnComplete || !ThreadIDShaped(p.Thread) {
		return "", false
	}
	return p.Thread, true
}

// Kept reports whether Codex keeps thread id as a conversation of the
// person's with the terminal program in dir (Thread.AgentIn): its file is
// in Codex's folder home and its first line names dir.
func Kept(home, id, dir string) bool {
	return id != "" && AgentConversation(home, dir, []Reported{{ID: id}}) == id
}

// systemConfigDir is the folder of Codex's system-wide settings.
var systemConfigDir = "/etc/codex"

// The bounds of a settings file OwnSetting decodes; a file past any of them
// counts as holding the setting, without being decoded. A real Codex config
// is a few KB, and one with dozens of MCP servers stays well under
// maxConfigFile (64 KiB). The TOML decoder takes time that grows with the
// square of a key's dotted parts and of the depth of nested arrays and
// tables, so those are refused by a single pass over the text first
// (tomlShapeOK): at these limits the worst file decodes in milliseconds.
const (
	maxConfigFile  = 64 << 10
	maxConfigDepth = 16
	maxConfigDots  = 16
)

// Setting is what the person's config files say of a setting.
type Setting int

const (
	// SettingNone is no such setting in any file Codex reads.
	SettingNone Setting = iota
	// SettingOwn is the setting in one of them.
	SettingOwn
	// SettingUnread is no file that has it, but one Arbor could not read
	// for certain: it can't be read or decoded, or it is past the bounds
	// above. Arbor takes it as the person's own, never overriding on doubt.
	SettingUnread
)

// OwnSetting reports whether the person has a setting named key of their
// own that a start of Codex in dir would read, or may have one in a file
// Arbor could not read for certain (SettingOf).
func OwnSetting(home, dir, key string) bool {
	return SettingOf(home, dir, key) != SettingNone
}

// SettingOf is what the person's config files say of the setting named key
// that a start of Codex in dir would read: in config.toml or
// managed_config.toml in Codex's folder home (at the top or in any
// [profiles] table), in the system ones, or in a .codex/config.toml of dir
// or a folder above it. A file that has it beats one that can't be read.
func SettingOf(home, dir, key string) Setting {
	found := SettingNone
	for _, f := range settingFiles(home, dir) {
		switch settingIn(f, key) {
		case SettingOwn:
			return SettingOwn
		case SettingUnread:
			found = SettingUnread
		case SettingNone:
		}
	}
	return found
}

// settingFiles are the files SettingOf reads for a start of Codex in dir.
func settingFiles(home, dir string) []string {
	var files []string
	if home != "" {
		files = append(files, filepath.Join(home, "config.toml"), filepath.Join(home, "managed_config.toml"))
	}
	files = append(files, filepath.Join(systemConfigDir, "config.toml"), filepath.Join(systemConfigDir, "managed_config.toml"))
	if dir != "" && filepath.IsAbs(dir) {
		for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
			files = append(files, filepath.Join(d, ".codex", "config.toml"))
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	return files
}

// settingRead is what settingIn found in one file as it was then.
type settingRead struct {
	size int64
	mod  time.Time
	is   Setting
}

var (
	settingsMu   sync.Mutex
	settingsSeen = map[string]settingRead{}
)

// settingIn is what the TOML file at path says of key, at its top or in a
// table of [profiles], decoded as a whole (github.com/BurntSushi/toml):
// SettingUnread for a file that can't be read or decoded, one past the
// bounds above, or a profiles value that is not a table of tables. The
// answer is kept per file and key while the file's size and modification
// time stay the same, so a poll or a burst of starts decodes it once.
func settingIn(path, key string) Setting {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return SettingNone
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfigFile {
		return SettingUnread
	}
	seen := path + "\x00" + key
	settingsMu.Lock()
	r, ok := settingsSeen[seen]
	settingsMu.Unlock()
	if ok && r.size == info.Size() && r.mod.Equal(info.ModTime()) {
		return r.is
	}
	is := decodedSetting(path, key)
	settingsMu.Lock()
	settingsSeen[seen] = settingRead{size: info.Size(), mod: info.ModTime(), is: is}
	settingsMu.Unlock()
	return is
}

func decodedSetting(path, key string) Setting {
	f, err := os.Open(path)
	if err != nil {
		return SettingUnread
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxConfigFile+1))
	if err != nil || len(data) > maxConfigFile {
		return SettingUnread
	}
	text := strings.TrimPrefix(string(data), "\xef\xbb\xbf")
	if !tomlShapeOK(text) {
		return SettingUnread
	}
	var doc map[string]any
	if _, err := toml.Decode(text, &doc); err != nil {
		return SettingUnread
	}
	if _, ok := doc[key]; ok {
		return SettingOwn
	}
	raw, ok := doc["profiles"]
	if !ok {
		return SettingNone
	}
	profiles, ok := raw.(map[string]any)
	if !ok {
		return SettingUnread
	}
	unread := false
	for _, p := range profiles {
		profile, ok := p.(map[string]any)
		if !ok {
			unread = true
			continue
		}
		if _, ok := profile[key]; ok {
			return SettingOwn
		}
	}
	if unread {
		return SettingUnread
	}
	return SettingNone
}

// tomlShapeOK reports whether text stays within maxConfigDepth nested
// arrays and tables (brackets and braces) and maxConfigDots dots in a row of
// bare or quoted words (a dotted key; a number has one), read once, with
// strings and comments skipped. A string left open runs to the end.
func tomlShapeOK(text string) bool {
	depth, dots := 0, 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '#':
			for i < len(text) && text[i] != '\n' {
				i++
			}
			dots = 0
		case c == '"' || c == '\'':
			i = stringEnd(text, i)
		case c == '[' || c == '{':
			if depth++; depth > maxConfigDepth {
				return false
			}
			dots = 0
		case c == ']' || c == '}':
			depth--
			dots = 0
		case c == '.':
			if dots++; dots > maxConfigDots {
				return false
			}
		case c == ' ' || c == '\t' || c == '-' || c == '_' || c == '+' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
		default:
			dots = 0
		}
	}
	return true
}

// stringEnd is the index of the last byte of the TOML string that opens at
// text[i] (basic or literal, on one line or three-quoted), len(text)-1 when
// it is never closed.
func stringEnd(text string, i int) int {
	q := text[i]
	if strings.HasPrefix(text[i:], strings.Repeat(string(q), 3)) {
		closeAt := strings.Index(text[i+3:], strings.Repeat(string(q), 3))
		if q == '"' {
			closeAt = closingQuotes(text, i+3)
		}
		if closeAt < 0 {
			return len(text) - 1
		}
		end := i + 3 + closeAt + 3
		for end < len(text) && text[end] == q {
			end++
		}
		return end - 1
	}
	for j := i + 1; j < len(text); j++ {
		switch {
		case q == '"' && text[j] == '\\':
			j++
		case text[j] == q || text[j] == '\n':
			return j
		}
	}
	return len(text) - 1
}

// closingQuotes is where, after from, the three quotes closing a
// three-quoted basic string begin (escaped quotes skipped), relative to from;
// -1 when there are none.
func closingQuotes(text string, from int) int {
	for j := from; j < len(text); j++ {
		switch {
		case text[j] == '\\':
			j++
		case strings.HasPrefix(text[j:], "\"\"\""):
			return j - from
		}
	}
	return -1
}
