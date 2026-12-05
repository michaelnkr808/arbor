// Package notify tells the user that something needs them: it rings the
// terminal bell and posts a desktop notification (macOS or Linux).
//
// The idea in plain words: when you are in another workspace you will not see
// an agent's row turn red, so Arbor taps you on the shoulder. The bell is one
// character ("\a") written to the terminal. The notification is a call to
// the system's own small program: on macOS osascript, which can run a
// one-line AppleScript,
//
//	display notification "text" with title "title"
//
// and on Linux notify-send (libnotify), which takes the title and the text as
// two arguments. When that program is not there the notification is simply
// not posted; the bell still rings.
//
// Both calls are slow or can fail, so callers run them inside a tea.Cmd (a
// goroutine), never inside Update. Only names go in the text: never a reason,
// never agent output.
package notify

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// BellString is the character that makes a terminal beep or flash.
const BellString = "\a"

// keyVariables are removed from the environment of the program that runs, the
// same list as internal/claudecode, so an API key is never passed on.
//
// The list itself is shared: keys.StrippedEnv.
var keyVariables = keys.StrippedEnv()

// Notifier rings the bell and posts notifications. Make one with New; tests
// change the fields to point at a fake program and a buffer.
type Notifier struct {
	// Bin is the notification program (a name looked up on PATH, or a path):
	// osascript, or notify-send. A program whose file name is notify-send is
	// given notify-send's arguments, any other one osascript's.
	Bin string
	// Timeout limits one call of it.
	Timeout time.Duration
	// Out is where the bell character goes. It is os.Stdout in the app.
	Out io.Writer
}

// New returns a Notifier that uses the real notification program of this
// system (osascript on macOS, notify-send elsewhere) and the real terminal.
func New() *Notifier {
	return &Notifier{Bin: programFor(runtime.GOOS), Timeout: 5 * time.Second, Out: os.Stdout}
}

// programFor is the notification program of an operating system.
func programFor(goos string) string {
	if goos == "darwin" {
		return "osascript"
	}
	return "notify-send"
}

// Available reports whether the notification program can be found.
func (n *Notifier) Available() bool {
	_, err := exec.LookPath(n.Bin)
	return err == nil
}

// Ring writes one bell character to the terminal.
func (n *Notifier) Ring() {
	if n.Out != nil {
		_, _ = io.WriteString(n.Out, BellString) // a failed bell is not worth reporting
	}
}

// Alert is one event: one bell and one notification. The bell comes first
// because it cannot fail slowly. The error is from the notification only.
func (n *Notifier) Alert(ctx context.Context, title, text string) error {
	n.Ring()
	return n.Post(ctx, title, text)
}

// Post shows a desktop notification by running the program. The context lets
// the caller cancel it; a timeout is added on top.
func (n *Notifier) Post(ctx context.Context, title, text string) error {
	ctx, cancel := context.WithTimeout(ctx, n.Timeout)
	defer cancel()
	// exec.CommandContext starts the program; when ctx ends the program is
	// killed. The text is passed as arguments, so no shell sees it.
	cmd := exec.CommandContext(ctx, n.Bin, n.args(title, text)...)
	cmd.Env = cleanEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w: %s", filepath.Base(n.Bin), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// args is the command line for one notification.
func (n *Notifier) args(title, text string) []string {
	if filepath.Base(n.Bin) == "notify-send" {
		// "--" so a title or text that starts with "-" is not an option.
		return []string{"--app-name=Arbor", "--", plain(title), plain(text)}
	}
	return []string{"-e", script(title, text)}
}

// plain makes s safe for notify-send: control characters become spaces, and
// the three characters a notification server may read as markup in the body
// (& < >) are written as entities, so a name like "a<b>" shows as it is
// instead of being read as a tag.
func plain(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r < ' ' || r == 0x7f:
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// script builds the one-line AppleScript for a notification.
func script(title, text string) string {
	return `display notification "` + Escape(text) + `" with title "` + Escape(title) + `"`
}

// Escape makes s safe inside an AppleScript string in double quotes: a
// backslash or a quote gets a backslash in front, and line breaks and other
// control characters become spaces (a quote or backslash left alone could end
// the string early and let the rest run as script).
func Escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\\' || r == '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < ' ' || r == 0x7f:
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// cleanEnv returns the current environment minus the key variables.
func cleanEnv() []string {
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !isKeyVariable(name) {
			env = append(env, kv)
		}
	}
	return env
}

// isKeyVariable reports whether name is one of the key variables.
func isKeyVariable(name string) bool {
	for _, key := range keyVariables {
		if name == key {
			return true
		}
	}
	return false
}
