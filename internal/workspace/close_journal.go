package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const CloseJournalFile = "close-journal.json"

const (
	CloseTyping   = "typing"
	CloseWaiting  = "waiting"
	CloseStopping = "stopping"
	CloseStarting = "starting"
)

type CloseJournalEntry struct {
	Token      string    `json:"token"`
	Project    string    `json:"project"`
	Node       string    `json:"node"`
	Name       string    `json:"name"`
	Label      string    `json:"label,omitempty"`
	Dir        string    `json:"dir"`
	OldID      string    `json:"old_id"`
	Transcript string    `json:"transcript"`
	Offset     int64     `json:"offset"`
	Stage      string    `json:"stage"`
	NewID      string    `json:"new_id,omitempty"`
	Lead       bool      `json:"lead,omitempty"`
	Outside    bool      `json:"outside,omitempty"`
	WrapUp     bool      `json:"wrap_up,omitempty"`
	Told       bool      `json:"told,omitempty"`
	MaybeSent  bool      `json:"maybe_sent,omitempty"`
	TellToken  string    `json:"tell_token,omitempty"`
	TellUntil  time.Time `json:"tell_until,omitempty"`
	At         time.Time `json:"at"`
}

type closeJournalFile struct {
	Closes map[string]CloseJournalEntry `json:"closes"`
}

var errJournalBusy = errors.New(CloseJournalFile + " is being changed by another Arbor window")

func (w *Workspace) closeJournalPath() string { return filepath.Join(w.home, CloseJournalFile) }

func (w *Workspace) CloseJournal() (map[string]CloseJournalEntry, error) {
	var f closeJournalFile
	if _, err := readJSON(w.closeJournalPath(), &f); err != nil {
		return map[string]CloseJournalEntry{}, err
	}
	if f.Closes == nil {
		f.Closes = map[string]CloseJournalEntry{}
	}
	return f.Closes, nil
}

func (w *Workspace) HasCloseJournal() bool {
	_, err := os.Stat(w.closeJournalPath())
	return err == nil
}

func (w *Workspace) ChangeCloseJournal(change func(map[string]CloseJournalEntry) error) error {
	if err := w.checkDirInsideHome(w.home); err != nil {
		return err
	}
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return err
	}
	lock, err := flockFor(w.closeJournalPath()+".lock", 3*time.Second, errJournalBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	all, err := w.CloseJournal()
	if err != nil {
		return err
	}
	if err := change(all); err != nil {
		return err
	}
	if len(all) == 0 {
		if err := os.Remove(w.closeJournalPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	data, err := json.MarshalIndent(closeJournalFile{Closes: all}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(w.closeJournalPath(), data)
}

func (w *Workspace) PutCloseJournal(key string, e CloseJournalEntry) error {
	return w.ChangeCloseJournal(func(all map[string]CloseJournalEntry) error {
		all[key] = e
		return nil
	})
}

func (w *Workspace) StageCloseJournal(key, token, stage, newID string) error {
	return w.UpdateCloseJournal(key, token, func(e *CloseJournalEntry) {
		e.Stage = stage
		if newID != "" {
			e.NewID = newID
		}
	})
}

func (w *Workspace) UpdateCloseJournal(key, token string, change func(*CloseJournalEntry)) error {
	return w.ChangeCloseJournal(func(all map[string]CloseJournalEntry) error {
		e, ok := all[key]
		if !ok || e.Token != token {
			return nil
		}
		change(&e)
		all[key] = e
		return nil
	})
}

func (w *Workspace) DropCloseJournal(key, token string) error {
	return w.ChangeCloseJournal(func(all map[string]CloseJournalEntry) error {
		if e, ok := all[key]; ok && e.Token == token {
			delete(all, key)
		}
		return nil
	})
}
