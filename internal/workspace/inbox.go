package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// This file is the inbox's one file (internal/inboxview): the items the owner
// dismissed with x.
//
// The idea in plain words: the inbox lists what waits on the owner. A flag
// (a stopped autopilot run) or a pull request the owner has seen can be put
// away with x, and it should stay away after a restart, but come back when something new
// happens (a new failure, a new comment). So what is kept is a key per item
// that already carries what makes it new (the inbox builds it): a new failure
// or a new comment is a new key, which is not in the file. Nothing else of
// the inbox is written anywhere.

// InboxDismissFile is the file's name in the Arbor home.
const InboxDismissFile = "inbox-dismissed.json"

// maxInboxDismissed is how many keys the file keeps; the oldest go first. A
// key whose item is long gone is never shown again anyway, so the file only
// has to remember the recent ones.
const maxInboxDismissed = 500

// maxInboxKey keeps one key to a sane size.
const maxInboxKey = 400

// inboxDismissFile is the JSON shape of the file: each key and when it was
// dismissed.
type inboxDismissFile struct {
	Keys map[string]time.Time `json:"keys"`
}

func (w *Workspace) inboxDismissPath() string {
	return filepath.Join(w.home, InboxDismissFile)
}

// ReadInboxDismissed reads the dismissed keys. A missing file is none; a file
// that can't be read or is damaged gives none and an error, and is left as it
// is (the next dismiss writes a fresh one).
func (w *Workspace) ReadInboxDismissed() (map[string]bool, error) {
	f, err := w.readInboxDismiss()
	out := map[string]bool{}
	for k := range f.Keys {
		out[k] = true
	}
	return out, err
}

func (w *Workspace) readInboxDismiss() (inboxDismissFile, error) {
	f := inboxDismissFile{Keys: map[string]time.Time{}}
	data, err := os.ReadFile(w.inboxDismissPath())
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, fmt.Errorf("read %s: %w", InboxDismissFile, err)
	}
	var got inboxDismissFile
	if err := json.Unmarshal(data, &got); err != nil {
		return f, fmt.Errorf("%s is damaged: %w", InboxDismissFile, err)
	}
	for k, at := range got.Keys {
		if k != "" && len(k) <= maxInboxKey {
			f.Keys[k] = at
		}
	}
	return f, nil
}

// DismissInbox adds a key to the file, under a lock so two Arbor windows never
// lose each other's dismiss, and writes it atomically (0600). Only the newest
// maxInboxDismissed keys are kept.
func (w *Workspace) DismissInbox(key string, at time.Time) error {
	if key == "" || len(key) > maxInboxKey || strings.ContainsAny(key, "\x00\n\r") {
		return errors.New("not an inbox key")
	}
	lock, err := flockWait(w.inboxDismissPath() + ".lock")
	if errors.Is(err, ErrLockBusy) {
		return errors.New("the inbox file is busy in another Arbor window, try again")
	}
	if err != nil {
		return err
	}
	defer lock.Release()
	f, err := w.readInboxDismiss()
	if err != nil {
		f = inboxDismissFile{Keys: map[string]time.Time{}} // a damaged file is replaced
	}
	f.Keys[key] = at
	if len(f.Keys) > maxInboxDismissed {
		keys := make([]string, 0, len(f.Keys))
		for k := range f.Keys {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if !f.Keys[keys[i]].Equal(f.Keys[keys[j]]) {
				return f.Keys[keys[i]].After(f.Keys[keys[j]])
			}
			return keys[i] < keys[j]
		})
		for _, k := range keys[maxInboxDismissed:] {
			delete(f.Keys, k)
		}
	}
	return writeJSON(w.inboxDismissPath(), f)
}
