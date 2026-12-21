package setupscan

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// RecordFile is setup's record in Arbor's home: which projects "arbor
// setup" added, and which were Arbor's already when it ran. "arbor setup
// --undo" reads it to take back only what setup added.
const RecordFile = "setup.json"

// Record is the JSON of setup.json.
type Record struct {
	// Added are the projects setup added, oldest first. Only these are ever
	// removed by --undo.
	Added []AddedProject `json:"added"`
	// Existed are the projects that were on Arbor's list already when a setup
	// ran (Personal left out). Setup never claims them.
	Existed []KnownProject `json:"existed,omitempty"`
	// Taken are the sessions setup took over where they run (a pane on
	// Arbor's own tmux server): by their process, so a later setup shows
	// them as taken over already and --undo asks before it removes their
	// project. One whose process has ended is forgotten at the next write.
	Taken []TakenSession `json:"taken,omitempty"`
}

// TakenSession is one session setup took over where it runs.
type TakenSession struct {
	PID       int       `json:"pid"`
	Start     string    `json:"start"`
	Cwd       string    `json:"cwd"`
	ProjectID string    `json:"project_id"`
	Filed     string    `json:"filed,omitempty"` // the tmux session setup filed under the project, if it did
	At        time.Time `json:"at"`
}

// key is the taken session's process, as Move.key.
func (t TakenSession) key() string { return Move{PID: t.PID, Start: t.Start}.key() }

// AddedProject is one project setup added.
type AddedProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	// Added is the project's own "added" time on Arbor's list, which is when
	// setup added it. A project on the list with another time was removed and
	// added again since, by someone else: --undo leaves it alone.
	Added time.Time `json:"added"`
}

// KnownProject is a project that was Arbor's before setup ran.
type KnownProject struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

// RecordPath is where setup.json lives in an Arbor home.
func RecordPath(arborHome string) string { return filepath.Join(arborHome, RecordFile) }

// LoadRecord reads setup.json. found is false when there is none (an empty
// Record). A damaged file is an error, and nothing is written over it.
func LoadRecord(arborHome string) (rec Record, found bool, err error) {
	data, err := os.ReadFile(RecordPath(arborHome))
	if errors.Is(err, fs.ErrNotExist) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return Record{}, true, fmt.Errorf("%s is damaged (fix or delete it): %w", RecordPath(arborHome), err)
	}
	return rec, true, nil
}

// saveRecord writes setup.json through a temporary file renamed over it,
// readable by the user only, as Arbor's other files are. A record with no
// added project is removed instead: nothing is left to undo.
func saveRecord(arborHome string, rec Record) error {
	path := RecordPath(arborHome)
	if len(rec.Added) == 0 && len(rec.Taken) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(arborHome, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(arborHome, "setup-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // gone after the rename; removes it on a failure
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// existedIndex is the index of a project id in rec.Existed, -1 when absent.
func (rec Record) existedIndex(id string) int {
	for i, k := range rec.Existed {
		if k.ID == id {
			return i
		}
	}
	return -1
}

// addedIndex is the index of a project id in rec.Added, -1 when absent.
func (rec Record) addedIndex(id string) int {
	for i, a := range rec.Added {
		if a.ID == id {
			return i
		}
	}
	return -1
}
