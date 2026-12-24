// Package workspace holds everything Arbor keeps on disk except settings.json:
// the list of projects, each project's saved session, the roles and the
// daily log. It is data only: no UI and no Bubbletea.
//
// The layout under the Arbor home folder is:
//
//	projects.json                  the project list
//	projects/<id>/session.json     one project's conversation tree
//	log/<YYYY-MM-DD>.md            one file per day
//	roles/*.md                     identities: roles and their variants
//
// The JSON files are written to a temporary file first and then renamed into
// place, so a crash never leaves a half-written file. The daily log is
// different: each event is added with a single append, so two Arbor windows
// can write the same day without losing each other's lines. Folders are created
// with mode 0700 and files with 0600, because they hold private conversations.
package workspace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Folder and file permissions: only the owner may read or write.
const (
	dirMode  = 0o700
	fileMode = 0o600
)

// Workspace is a handle on one Arbor home folder. Share one handle per home
// folder: its lock only protects callers that use the same handle.
type Workspace struct {
	home string
	// mu makes each read-change-write cycle run one at a time, so two
	// goroutines can't overwrite each other's change.
	mu  sync.Mutex
	now func() time.Time
	// claimNotices is what the owner is to be told about the close-claims
	// file (TakeCloseClaimNotices); guarded by mu.
	claimNotices []string
	startAsides  []string
	skippedTrees sync.Map
}

// DefaultHome returns <user config dir>/arbor, the real home folder.
func DefaultHome() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find config directory: %w", err)
	}
	return filepath.Join(dir, "arbor"), nil
}

// Open returns a Workspace for the given home folder. It does not create
// anything on disk; folders appear when something is first written.
func Open(home string) *Workspace {
	return &Workspace{home: home, now: time.Now}
}

// Home returns the home folder path.
func (w *Workspace) Home() string { return w.home }

// SetClock replaces the clock, which tests use to get predictable times. Call
// it before sharing the Workspace between goroutines.
func (w *Workspace) SetClock(now func() time.Time) { w.now = now }

// readJSON reads a JSON file into v. A missing file is not an error: it
// returns false and leaves v alone. A damaged file returns an error that names
// the file, and nothing is written, so the damaged file is never overwritten.
func readJSON(path string, v any) (bool, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("%s is damaged (fix or delete it): %w", path, err)
	}
	return true, nil
}

// writeJSON saves v as indented JSON, atomically.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	return writeFileAtomic(path, data)
}

// writeFileAtomic writes data to path through a temporary file in the same
// folder, syncs it, then renames it over path (the same idea as tree.Save).
func writeFileAtomic(path string, data []byte) error {
	return writeFileAtomicMode(path, data, fileMode)
}

// writeFileAtomicMode is writeFileAtomic with the permission bits of the new
// file chosen by the caller (a role file the owner made 0644 stays 0644).
func writeFileAtomicMode(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("create folder %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "write-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	// Remove the temp file on any failure; after a successful rename it no
	// longer exists, so this does nothing.
	defer os.Remove(tmp.Name())

	// CreateTemp already uses 0600; saying so explicitly keeps it true.
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return fmt.Errorf("set permissions on %s: %w", path, err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	// Sync forces the bytes onto the disk before the rename.
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// appendLine adds one whole line to a file (creating it if needed) with a
// single write. O_APPEND makes the system place each write at the current end
// of the file, so writers in different processes don't overwrite each other.
func appendLine(path, line string) error {
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return fmt.Errorf("create folder for %s: %w", path, err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, fileMode)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	if _, err := f.WriteString(line); err != nil {
		f.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	return nil
}
