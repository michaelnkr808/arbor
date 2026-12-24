package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/procgroup"
)

// PATH repair for `arbor attach` and the desk start. (`arbor report`, `list`,
// `--act` and `mcp serve` look with agentprograms.go, which asks the
// interactive login shell first and the plain one only when that was silent.)
//
// The idea in plain words: when another computer runs `ssh mac arbor report`,
// the command gets a bare PATH (/usr/bin:/bin:/usr/sbin:/sbin), because no
// login shell ran. On a Mac that leaves out where tmux, claude, codex and git
// usually live (/opt/homebrew/bin, ~/.local/bin). So when a program Arbor needs
// is missing, Arbor asks the owner's login shell once what its PATH is and
// adds the folders it does not have to its own PATH, behind the ones it has
// (before the standard system folders), for itself and everything it starts.
// It asks the login shell first (-lc), which reads the files meant for a
// login; only when something is still missing does it ask an interactive login
// shell (-ilc), which also runs the files meant for a terminal (plugin
// managers and the like). The shell may print anything
// while it starts (a banner, a fortune, terminal codes); only the one line
// that begins with a marker made up for this run is read.

// loginShellOff is false in the normal build; the scenario build can set it so
// no login shell is ever run.
var loginShellOff bool

// loginShellTimeout limits the login shell's answer.
const loginShellTimeout = 5 * time.Second

// pathRepair is what repairPath needs; tests replace the parts.
type pathRepair struct {
	LookPath func(string) (string, error)
	Getenv   func(string) string
	Setenv   func(key, value string) error
	// AskShell runs the shell with flags ("-lc" or "-ilc") and script (stdin
	// from /dev/null) and returns what it printed on stdout.
	AskShell func(ctx context.Context, shell, flags, script string) ([]byte, error)
	Known    []string
}

// realPathRepair works on this process.
func realPathRepair() pathRepair {
	return pathRepair{LookPath: exec.LookPath, Getenv: os.Getenv, Setenv: os.Setenv, AskShell: askLoginShell, Known: knownFolders()}
}

// repairPath makes sure every program in need is on PATH, asking the login
// shell for its PATH when one is not. The error names what is still missing.
func repairPath(need []string) error { return realPathRepair().repair(need) }

func (p pathRepair) missing(need []string) []string {
	var out []string
	for _, name := range need {
		if _, err := p.LookPath(name); err != nil {
			out = append(out, name)
		}
	}
	return out
}

func (p pathRepair) shell() string {
	shell := p.Getenv("SHELL")
	if shell == "" || !filepath.IsAbs(shell) {
		return "/bin/sh"
	}
	return shell
}

func (p pathRepair) ask(shell, flags string, timeout time.Duration) (string, bool) {
	marker, err := newMarker()
	if err != nil {
		return "", false
	}
	// The marker is printed from two halves, so the script's own text never
	// holds it (a shell that echoes its command line can't fake the answer).
	half := len(marker) / 2
	value := `"$PATH"`
	if filepath.Base(shell) == "fish" { // fish keeps PATH as a list; quoted it is joined with spaces
		value = "(string join : $PATH)"
	}
	script := fmt.Sprintf("printf '\\n%%s%%s%%s\\n' '%s' '%s' %s", marker[:half], marker[half:], value)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, _ := p.AskShell(ctx, shell, flags, script) // a shell that fails may still have answered
	return parseShellPath(out, marker)
}

func (p pathRepair) repair(need []string) error {
	gone := p.missing(need)
	if len(gone) == 0 {
		return nil
	}
	if loginShellOff {
		return &notOnPath{gone: gone}
	}
	shell := p.shell()
	// The login shell first; an interactive one only if that was not enough.
	for _, flags := range []string{"-lc", "-ilc"} {
		if found, ok := p.ask(shell, flags, loginShellTimeout); ok {
			p.Setenv("PATH", mergePathCallerFirst(found, p.Getenv("PATH")))
			gone = p.missing(need)
		}
		if len(gone) == 0 {
			return nil
		}
	}
	return &notOnPath{gone: gone, shell: shell}
}

type notOnPath struct {
	gone   []string
	shell  string
	silent bool
	at     string
}

func (e *notOnPath) Error() string {
	where := "not found on PATH"
	if e.silent {
		return fmt.Sprintf("%s %s, and your login shell (%s) gave no answer, so Arbor can't tell whether %s installed; it asks again later",
			strings.Join(e.gone, " and "), where, e.shell, plainList(e.gone, "it is", "they are"))
	}
	if e.at != "" {
		return fmt.Sprintf("%s %s, but Claude Code is at %s; add its folder to the PATH your login shell (%s) sets",
			strings.Join(e.gone, " and "), where, e.at, e.shell)
	}
	if e.shell != "" {
		where += ", nor on the PATH of your login shell (" + e.shell + ")"
	}
	return fmt.Sprintf("%s %s; install %s or add %s to your PATH",
		strings.Join(e.gone, " and "), where, plainList(e.gone, "it", "them"), plainList(e.gone, "its folder", "their folders"))
}

// startNeeds is what the start of a desk wants on PATH. tmux always. claude
// too when Arbor was started over ssh (the short ssh PATH is where it is
// missing: a Mac has it under ~/.local/bin, a Linux box often under
// ~/.npm-global/bin or a version manager), the same two programs `arbor
// report` asks for. Not asked at a plain terminal: someone without claude
// (codex only) would pay for a login shell on every start.
func startNeeds(getenv func(string) string) []string {
	need := []string{"tmux"}
	for _, v := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		if getenv(v) != "" {
			return append(need, "claude")
		}
	}
	return need
}

// plainList picks the singular or plural word for a list.
func plainList(list []string, one, many string) string {
	if len(list) == 1 {
		return one
	}
	return many
}

// newMarker is a line marker no shell startup file can print by chance.
func newMarker() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "ARBOR_PATH_" + hex.EncodeToString(b) + "=", nil
}

// askLoginShell runs the login shell with flags (-lc, or -ilc for an
// interactive one), with nothing on stdin and stderr thrown away.
func askLoginShell(ctx context.Context, shell, flags, script string) ([]byte, error) {
	ctx, left, err := loginShells.enter(ctx)
	if err != nil {
		return nil, err
	}
	defer left()
	cmd := exec.CommandContext(ctx, shell, flags, script)
	cmd.Stdin = nil // /dev/null
	cmd.SysProcAttr = keys.NoTerminal()
	cmd.Cancel = func() error { procgroup.Kill(cmd); return nil }
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.WaitDelay = time.Second // a startup file that left something running holds the pipe
	raise := loginShells.endOnSignal()
	err = cmd.Run()
	raise(func() { procgroup.Kill(cmd) })
	return out.Bytes(), err
}

// parseShellPath finds the line that starts with the marker (after any
// terminal codes on the same line) and returns the PATH after it, keeping only
// absolute folders. The last such line wins. false when there is none.
func parseShellPath(out []byte, marker string) (string, bool) {
	var found string
	ok := false
	for _, line := range strings.Split(string(out), "\n") {
		i := strings.Index(line, marker)
		if i < 0 {
			continue
		}
		rest := strings.TrimRight(line[i+len(marker):], "\r\t ")
		if path := absoluteFolders(rest); path != "" {
			found, ok = path, true
		}
	}
	return found, ok
}

func absoluteFolders(path string) string {
	var keep []string
	for _, dir := range strings.Split(path, ":") {
		if filepath.IsAbs(dir) && !strings.ContainsFunc(dir, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			keep = append(keep, dir)
		}
	}
	return strings.Join(keep, ":")
}

// mergePathCallerFirst keeps every folder of the caller's PATH in its order and
// puts the shell's other folders just before the first standard system folder
// (/usr/bin, /bin, /usr/sbin, /sbin) of the caller's PATH, or at the end when it
// has none, so a program the caller put first is never shadowed by one the
// login shell knows about.
func mergePathCallerFirst(shellPath, old string) string {
	seen := map[string]bool{}
	var mine []string
	for _, dir := range strings.Split(old, ":") {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		mine = append(mine, dir)
	}
	var fresh []string
	for _, dir := range strings.Split(shellPath, ":") {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		fresh = append(fresh, dir)
	}
	at := len(mine)
	for i, dir := range mine {
		if dir == "/usr/bin" || dir == "/bin" || dir == "/usr/sbin" || dir == "/sbin" {
			at = i
			break
		}
	}
	all := append(append(append([]string{}, mine[:at]...), fresh...), mine[at:]...)
	return strings.Join(all, ":")
}

// mergePath puts the shell's folders first and keeps any folder of the old
// PATH the shell did not have.
func mergePath(shellPath, old string) string {
	seen := map[string]bool{}
	var all []string
	for _, dir := range append(strings.Split(shellPath, ":"), strings.Split(old, ":")...) {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		all = append(all, dir)
	}
	return strings.Join(all, ":")
}
