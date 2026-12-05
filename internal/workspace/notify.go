package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
)

// notifyFile is the name of the notification settings in the Arbor home.
const notifyFile = "notify.json"

// NotifyConfig is what notify.json holds: whether notifications are on at
// all, whether a "quiet" notice (an agent whose screen stopped changing) is
// sent, and the agent names that stay quiet.
//
// A kind of notice has its own switch here: a bool that defaults to on, with a
// pointer in notifyOnDisk. Keys in the file that Arbor no longer knows (the
// old handoff_notices) are ignored on load and kept as they are on save.
type NotifyConfig struct {
	Enabled      bool     `json:"enabled"`
	QuietNotices bool     `json:"quiet_notices"`
	Muted        []string `json:"muted"` // sorted, no duplicates
}

// DefaultNotifyConfig is the notify.json of a first run: everything on, nobody
// muted. It is also what a damaged or missing file stands for.
func DefaultNotifyConfig() NotifyConfig {
	return NotifyConfig{Enabled: true, QuietNotices: true}
}

// IsMuted reports whether the named agent is muted.
func (c NotifyConfig) IsMuted(name string) bool {
	for _, m := range c.Muted {
		if m == name {
			return true
		}
	}
	return false
}

// WithMuted returns a copy with name muted or unmuted, keeping Muted sorted.
func (c NotifyConfig) WithMuted(name string, muted bool) NotifyConfig {
	var list []string
	for _, m := range c.Muted {
		if m != name {
			list = append(list, m)
		}
	}
	if muted {
		list = append(list, name)
	}
	sort.Strings(list)
	c.Muted = list
	return c
}

// notifyOnDisk is the file's shape. Enabled is a pointer so a file that
// leaves it out (or an empty file) still means "on".
type notifyOnDisk struct {
	Enabled      *bool    `json:"enabled"`
	QuietNotices *bool    `json:"quiet_notices"`
	Muted        []string `json:"muted"`
}

// LoadNotify reads notify.json. A missing file means the defaults: on, nobody
// muted. A damaged file is an error and is left alone.
func (w *Workspace) LoadNotify() (NotifyConfig, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.loadNotify()
}

func (w *Workspace) loadNotify() (NotifyConfig, error) {
	var disk notifyOnDisk
	if _, err := readJSON(filepath.Join(w.home, notifyFile), &disk); err != nil {
		return DefaultNotifyConfig(), err
	}
	cfg := NotifyConfig{
		Enabled:      disk.Enabled == nil || *disk.Enabled,
		QuietNotices: disk.QuietNotices == nil || *disk.QuietNotices,
	}
	for _, name := range disk.Muted {
		cfg = cfg.WithMuted(name, true)
	}
	return cfg, nil
}

// SaveNotify writes notify.json atomically, replacing every setting: a
// change of one setting goes through UpdateNotify, so it never drops what
// another window changed meanwhile.
func (w *Workspace) SaveNotify(cfg NotifyConfig) error {
	lock, err := w.lockHomeFile(notifyLock, errNotifyBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.saveNotify(cfg)
}

// notify.json is shared by every Arbor window: each save of it holds this
// file lock in Arbor's home (see projectsLock), and so does SetMuted's read
// and write.
const notifyLock = "notify.lock"

var errNotifyBusy = errors.New("another Arbor window is busy with " + notifyFile + "; try again")

func (w *Workspace) saveNotify(cfg NotifyConfig) error {
	if cfg.Muted == nil {
		cfg.Muted = []string{} // write [] rather than null
	}
	path := filepath.Join(w.home, notifyFile)
	// Keys Arbor does not know (an old handoff_notices) are kept as they are,
	// so saving never drops anything of the owner's.
	out := map[string]json.RawMessage{}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &out)
		if out == nil {
			out = map[string]json.RawMessage{}
		}
	}
	for key, val := range map[string]any{"enabled": cfg.Enabled, "quiet_notices": cfg.QuietNotices, "muted": cfg.Muted} {
		raw, err := json.Marshal(val)
		if err != nil {
			return err
		}
		out[key] = raw
	}
	return writeJSON(path, out)
}

// UpdateNotify changes notify.json: under the file lock every Arbor window
// takes it reads the file fresh, lets change edit it, and writes it back, so
// two windows' changes never overwrite each other. A damaged file is an error
// and is left alone. It returns the settings as saved.
func (w *Workspace) UpdateNotify(change func(*NotifyConfig)) (NotifyConfig, error) {
	lock, err := w.lockHomeFile(notifyLock, errNotifyBusy)
	if err != nil {
		return DefaultNotifyConfig(), err
	}
	defer lock.Release()
	w.mu.Lock()
	defer w.mu.Unlock()
	cfg, err := w.loadNotify()
	if err != nil {
		return cfg, err
	}
	change(&cfg)
	muted := cfg.Muted
	cfg.Muted = nil
	for _, name := range muted { // sorted, no duplicates, whatever change did
		cfg = cfg.WithMuted(name, true)
	}
	return cfg, w.saveNotify(cfg)
}

// SetMuted mutes or unmutes one agent by name and saves (UpdateNotify).
func (w *Workspace) SetMuted(name string, muted bool) (NotifyConfig, error) {
	return w.UpdateNotify(func(c *NotifyConfig) { *c = c.WithMuted(name, muted) })
}
