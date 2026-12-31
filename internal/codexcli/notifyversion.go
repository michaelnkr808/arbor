package codexcli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Codex runs a notify command whose first word is its Computer Use helper
// and whose second is "turn-ended" its own way since release 0.175.0
// (legacy_notify.rs in its hooks crate): the helper gets those two words and
// only the turn's thread and turn ids, and a "--previous-notify" JSON list
// after them names a command Codex runs too, with the whole payload. Every
// release up to 0.174.0 runs that command as any other: all its words and the
// whole payload. In between no release is known, so Arbor stands back.
var (
	lastPlainNotify  = [3]int{0, 174, 0}
	firstChainNotify = [3]int{0, 175, 0}
)

// NotifyWay is how a Codex binary runs a Computer Use helper's notify.
type NotifyWay int

const (
	// NotifyUnknown is a binary whose version Arbor could not read for
	// certain, a development build, or one between lastPlainNotify and
	// firstChainNotify.
	NotifyUnknown NotifyWay = iota
	// NotifyPlain runs the helper as any notify command.
	NotifyPlain
	// NotifyChain runs the helper its own way and the command of its
	// "--previous-notify" list with the whole payload.
	NotifyChain
)

// TurnEnded is the second word of a Computer Use helper's notify command.
const TurnEnded = "turn-ended"

// PreviousNotify is the word before the JSON list of the command a Codex
// with NotifyChain runs after a Computer Use helper.
const PreviousNotify = "--previous-notify"

// HelperLine reports whether Codex from 0.175.0 runs the notify command
// words its Computer Use way: its first word is the helper
// (IsComputerUseHelper) and its second "turn-ended".
func HelperLine(words []string) bool {
	return len(words) >= 2 && IsComputerUseHelper(words[0]) && words[1] == TurnEnded
}

// IsComputerUseHelper is Codex's own test of a program as its Computer Use
// helper, outside Windows (legacy_notify.rs is_computer_use_helper): a path
// whose last parts are the helper's place in its macOS app, or a last name
// (after the last slash or backslash, trailing spaces and dots removed) that
// is its Windows helper's, with ASCII letters compared without case.
func IsComputerUseHelper(program string) bool {
	var parts []string
	for _, p := range strings.Split(program, "/") {
		if p != "" && p != "." {
			parts = append(parts, p)
		}
	}
	tail := []string{"SkyComputerUseClient.app", "Contents", "MacOS", "SkyComputerUseClient"}
	if len(parts) >= len(tail) && slicesEqual(parts[len(parts)-len(tail):], tail) {
		return true
	}
	name := program
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimRight(name, " .")
	return asciiEqualFold(name, "codex-computer-use.exe") || asciiEqualFold(name, "codex-computer-use-arm64.exe")
}

// asciiEqualFold reports whether a and b are the same bytes with ASCII
// letters compared without case, as Rust's eq_ignore_ascii_case: no other
// character is folded.
func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		if lowerASCII(a[i]) != lowerASCII(b[i]) {
			return false
		}
	}
	return true
}

func lowerASCII(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// versionLine is all Codex prints for --version: its package name and a
// release number.
var versionLine = regexp.MustCompile(`^codex-cli (0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\n?$`)

// VersionTimeout bounds one run of a Codex binary's --version.
var VersionTimeout = 5 * time.Second

type versionRead struct {
	size    int64
	mod     time.Time
	version [3]int
	known   bool
}

var (
	versionsMu   sync.Mutex
	versionsSeen = map[string]versionRead{}
)

// NotifyWayOf is how the Codex binary at program runs a Computer Use
// helper's notify, from what its --version prints (nothing else is read or
// run). The answer is kept per path while the file's size and modification
// time stay the same; a run that fails or times out is not kept.
func NotifyWayOf(program string) NotifyWay {
	v, known := versionOf(program)
	return notifyWayAt(v, known)
}

func AtLeast(program, release string) (yes, known bool) {
	v, known := versionOf(program)
	since, ok := versionIn("codex-cli " + release)
	return known && ok && !versionAfter(since, v), known && ok
}

func versionOf(program string) (v [3]int, known bool) {
	info, err := os.Stat(program)
	if err != nil || !info.Mode().IsRegular() || !filepath.IsAbs(program) {
		return v, false
	}
	versionsMu.Lock()
	r, ok := versionsSeen[program]
	versionsMu.Unlock()
	if ok && r.size == info.Size() && r.mod.Equal(info.ModTime()) {
		return r.version, r.known
	}
	ctx, cancel := context.WithTimeout(context.Background(), VersionTimeout)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, program, "--version")
	cmd.Env = cleanEnv()
	cmd.Stdout = &limitedBuffer{b: &out, max: 256}
	cmd.WaitDelay = time.Second
	ownGroup(cmd)
	if cmd.Run() != nil {
		return v, false
	}
	v, known = versionIn(out.String())
	versionsMu.Lock()
	versionsSeen[program] = versionRead{size: info.Size(), mod: info.ModTime(), version: v, known: known}
	versionsMu.Unlock()
	return v, known
}

// notifyWayOfVersion is NotifyWayOf for the text a --version printed.
func notifyWayOfVersion(text string) NotifyWay { return notifyWayAt(versionIn(text)) }

func versionIn(text string) (v [3]int, known bool) {
	m := versionLine.FindStringSubmatch(text)
	if m == nil {
		return v, false
	}
	for i := range v {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return [3]int{}, false
		}
		v[i] = n
	}
	return v, v != [3]int{}
}

func notifyWayAt(v [3]int, known bool) NotifyWay {
	switch {
	case !known:
		return NotifyUnknown
	case !versionAfter(v, lastPlainNotify):
		return NotifyPlain
	case !versionAfter(firstChainNotify, v):
		return NotifyChain
	}
	return NotifyUnknown
}

// versionAfter reports whether release a comes after release b.
func versionAfter(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// limitedBuffer keeps the first max bytes written to it and refuses more.
type limitedBuffer struct {
	b   *bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.b.Len()+len(p) > l.max {
		return 0, errTooLong
	}
	return l.b.Write(p)
}

var errTooLong = &tooLongError{}

type tooLongError struct{}

func (*tooLongError) Error() string { return "codex printed more than a version" }
