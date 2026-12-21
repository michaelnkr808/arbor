package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// This file reads hooks.json, the person's event hooks (docs/reference/hooks.md).
//
// The idea in plain words: a person can have Arbor run a program of their own
// when an agent needs them, finishes, fails, or is blocked. Which program runs for
// which event is written in one file in Arbor's home, by the person, by hand.
// Arbor only ever reads it: nothing in Arbor writes, creates or repairs it, so
// no request, reply or agent can put a hook there through Arbor. A file that
// someone else could have written (not the person's, or writable by the group
// or by everyone) is refused whole, and the reason is shown.

// hooksFile is the name of the hooks file in the Arbor home.
const hooksFile = "hooks.json"

// hooksLock is the file lock one Arbor window holds while it is the window
// that runs hooks, so two windows never run the same hook twice.
const hooksLock = "hooks.lock"

// The event words of hooks.json. Within version 1 words may be added, never
// renamed or removed (docs/reference/hooks.md).
const (
	HookNeedsYou = "needs_you"
	HookFinished = "finished"
	HookBlocked  = "blocked"
	HookFailed   = "failed"
)

// HookEvents is every event word hooks.json may name, in the order Settings
// shows them.
var HookEvents = []string{HookNeedsYou, HookFinished, HookBlocked, HookFailed}

// HookConfig is what hooks.json says, as Arbor will use it.
type HookConfig struct {
	// Path is the file's path, whether or not it exists.
	Path string
	// Exists is true when there is a file at Path.
	Exists bool
	// Hooks are the usable hooks: an event word to the program and its
	// arguments (argv, the program first). Empty when the file is missing or
	// refused.
	Hooks map[string][]string
	// Problems are what Arbor refused, in plain words, one per problem: the
	// whole file (damaged, someone else's, writable by others) or one entry
	// (an unknown event word, a program path that is not absolute). Empty
	// when there is none.
	Problems []string
}

// Has reports whether a usable hook is set for an event word.
func (c HookConfig) Has(event string) bool { return len(c.Hooks[event]) > 0 }

// Any reports whether at least one usable hook is set.
func (c HookConfig) Any() bool { return len(c.Hooks) > 0 }

// HooksPath is where hooks.json is (or would be).
func (w *Workspace) HooksPath() string { return filepath.Join(w.home, hooksFile) }

// fileOwner and currentUser are variables so a test can stand for a file of
// another user's (a test can't chown).
var (
	fileOwner = func(fi os.FileInfo) (uint32, bool) {
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			return 0, false
		}
		return st.Uid, true
	}
	currentUser = func() uint32 { return uint32(os.Getuid()) }
)

// LoadHooks reads hooks.json. A missing file is no hooks and no problem. It
// never writes anything.
func (w *Workspace) LoadHooks() HookConfig {
	cfg := HookConfig{Path: w.HooksPath(), Hooks: map[string][]string{}}
	// One open file is checked and read, so the check and the read can't see
	// two different files. A symlink is followed: the file it points to is
	// the one that counts. O_NONBLOCK: a named pipe put there must not hang
	// the open; it is refused below as not a plain file.
	f, err := os.OpenFile(cfg.Path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return cfg
	}
	cfg.Exists = true
	refuse := func(why string) HookConfig {
		cfg.Problems = append(cfg.Problems, why)
		return cfg
	}
	if err != nil {
		return refuse("hooks.json can't be read: " + err.Error())
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return refuse("hooks.json can't be read: " + err.Error())
	}
	if !fi.Mode().IsRegular() {
		return refuse("hooks.json is not a plain file, so no hook runs")
	}
	if uid, ok := fileOwner(fi); !ok || uid != currentUser() {
		return refuse("hooks.json is not your own file, so no hook runs (it must belong to you)")
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return refuse(fmt.Sprintf("hooks.json can be changed by others (mode %04o), so no hook runs: chmod go-w it", fi.Mode().Perm()))
	}
	data, err := io.ReadAll(io.LimitReader(f, maxHooksFile+1))
	if err == nil && len(data) > maxHooksFile {
		err = fmt.Errorf("it is larger than %d bytes", maxHooksFile)
	}
	if err != nil {
		return refuse("hooks.json can't be read: " + err.Error())
	}
	var raw map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&raw); err != nil || raw == nil {
		why := "it is not one JSON object"
		if err != nil {
			why = err.Error()
		}
		return refuse("hooks.json is damaged, so no hook runs: " + why)
	}
	known := map[string]bool{}
	for _, e := range HookEvents {
		known[e] = true
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, event := range keys {
		if !known[event] {
			cfg.Problems = append(cfg.Problems, fmt.Sprintf("hooks.json names an event Arbor does not know: %q (known: %s)", event, strings.Join(HookEvents, ", ")))
			continue
		}
		var argv []string
		if err := json.Unmarshal(raw[event], &argv); err != nil || len(argv) == 0 || argv[0] == "" {
			cfg.Problems = append(cfg.Problems, fmt.Sprintf("hooks.json: %s must be a list of words, the program first, such as [\"/path/to/program\", \"an argument\"]", event))
			continue
		}
		if !filepath.IsAbs(argv[0]) {
			cfg.Problems = append(cfg.Problems, fmt.Sprintf("hooks.json: the program of %s must be a full path starting with /, not %q", event, argv[0]))
			continue
		}
		if why := programProblem(argv[0]); why != "" {
			cfg.Problems = append(cfg.Problems, fmt.Sprintf("hooks.json: the program of %s, %s, %s, so it does not run", event, argv[0], why))
			continue
		}
		cfg.Hooks[event] = argv
	}
	return cfg
}

// maxHooksFile is the most of hooks.json Arbor reads.
const maxHooksFile = 1 << 20

// programProblem says why a hook's program can't be run, "" when it can: it
// must be a plain executable file that belongs to the person (or to the
// system, root) and that nobody else can change. Like hooks.json itself, a
// program someone else could change would let them choose what Arbor runs.
func programProblem(path string) string {
	fi, err := os.Stat(path) // a symlink is followed: the file it points to counts
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "does not exist"
	case err != nil:
		return "can't be read (" + err.Error() + ")"
	case !fi.Mode().IsRegular():
		return "is not a plain file"
	case fi.Mode().Perm()&0o111 == 0:
		return "is not executable"
	}
	if uid, ok := fileOwner(fi); !ok || uid != currentUser() && uid != 0 {
		return "is not your own file (it must belong to you, or to the system)"
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return fmt.Sprintf("can be changed by others (mode %04o): chmod go-w it", fi.Mode().Perm())
	}
	return ""
}

// HoldHooksLock tries once, without waiting, to take hooks.lock: true when
// this window now holds it (and runs the hooks). It is held until Release or
// until the process ends, so another window takes over only when this one
// is gone. errHooksBusy is not an error: another window holds it.
func (w *Workspace) HoldHooksLock() (*Lock, bool, error) {
	lock, err := w.lockHomeFileNow(hooksLock, errHooksBusy)
	if errors.Is(err, errHooksBusy) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return lock, true, nil
}

var errHooksBusy = errors.New("another Arbor window runs the hooks")

// lockHomeFileNow is lockHomeFile without the wait.
func (w *Workspace) lockHomeFileNow(name string, busy error) (*Lock, error) {
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return nil, fmt.Errorf("create folder %s: %w", w.home, err)
	}
	return flockFor(filepath.Join(w.home, name), 0, busy)
}
