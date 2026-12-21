package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const StartJournalFile = "start-journal.json"

type StartIntent struct {
	Token    string    `json:"token"`
	Project  string    `json:"project"`
	Node     string    `json:"node"`
	Name     string    `json:"name"`
	Conv     string    `json:"conv"`
	Dir      string    `json:"dir"`
	Session  string    `json:"session"`
	Writer   int       `json:"writer"`
	Server   string    `json:"server"`
	At       time.Time `json:"at"`
	WasPID   int       `json:"was_pid"`
	WasStart string    `json:"was_start"`
	WasPane  string    `json:"was_pane"`
}

type startJournalFile struct {
	Starts map[string]StartIntent `json:"starts"`
}

var errStartJournalBusy = errors.New(StartJournalFile + " is being changed by another Arbor window")

func StartIntentKey(project, node string) string { return project + "/" + node }

func (w *Workspace) startJournalPath() string { return filepath.Join(w.home, StartJournalFile) }

func (w *Workspace) HasStartJournal() bool {
	_, err := os.Lstat(w.startJournalPath())
	return err == nil
}

func (w *Workspace) StartJournal() (map[string]StartIntent, error) {
	var f startJournalFile
	if _, err := readJSON(w.startJournalPath(), &f); err != nil {
		return nil, err
	}
	if f.Starts == nil {
		f.Starts = map[string]StartIntent{}
	}
	return f.Starts, nil
}

func (w *Workspace) changeStartJournal(change func(map[string]StartIntent)) error {
	if err := w.checkDirInsideHome(w.home); err != nil {
		return err
	}
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return err
	}
	lock, err := flockFor(w.startJournalPath()+".lock", time.Second, errStartJournalBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	all, err := w.StartJournal()
	if err != nil {
		return err
	}
	change(all)
	if len(all) == 0 {
		if err := os.Remove(w.startJournalPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	data, err := json.MarshalIndent(startJournalFile{Starts: all}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(w.startJournalPath(), data)
}

func (w *Workspace) PutStartIntent(e StartIntent) error {
	return w.changeStartJournal(func(all map[string]StartIntent) {
		all[StartIntentKey(e.Project, e.Node)] = e
	})
}

func (w *Workspace) DropStartIntent(project, node, token string) error {
	return w.changeStartJournal(func(all map[string]StartIntent) {
		key := StartIntentKey(project, node)
		if e, ok := all[key]; ok && e.Token == token {
			delete(all, key)
		}
	})
}
