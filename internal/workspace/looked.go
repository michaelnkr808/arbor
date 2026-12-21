package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const LookedFile = "looked.json"

const maxLooked = 500

const maxLookedBytes = 64 << 10

type lookedFile struct {
	Projects map[string]time.Time `json:"projects"`
}

func (w *Workspace) lookedPath() string {
	return filepath.Join(w.home, LookedFile)
}

func lookedID(id string) bool {
	return id != "" && len(id) <= 200 && !strings.ContainsAny(id, "\x00\n\r")
}

func (w *Workspace) ReadLooked() (map[string]time.Time, error) {
	out := map[string]time.Time{}
	f, err := os.Open(w.lookedPath())
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("read %s: %w", LookedFile, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxLookedBytes+1))
	if err != nil {
		return out, fmt.Errorf("read %s: %w", LookedFile, err)
	}
	if len(data) > maxLookedBytes {
		return out, fmt.Errorf("%s is damaged: bigger than %d bytes", LookedFile, maxLookedBytes)
	}
	var got lookedFile
	if err := json.Unmarshal(data, &got); err != nil {
		return out, fmt.Errorf("%s is damaged: %w", LookedFile, err)
	}
	for id, at := range got.Projects {
		if lookedID(id) && !at.IsZero() {
			out[id] = at
		}
	}
	return out, nil
}

func (w *Workspace) StampLooked(ids []string, at time.Time) error {
	if at.IsZero() {
		return errors.New("no time to stamp")
	}
	lock, err := flockWait(w.lookedPath() + ".lock")
	if errors.Is(err, ErrLockBusy) {
		return errors.New("the looked file is busy in another Arbor window, try again")
	}
	if err != nil {
		return err
	}
	defer lock.Release()
	f, err := w.ReadLooked()
	if err != nil {
		f = map[string]time.Time{}
	}
	changed := false
	for _, id := range ids {
		if !lookedID(id) {
			continue
		}
		if old, ok := f[id]; ok && !at.After(old) {
			continue
		}
		f[id], changed = at, true
	}
	if !changed && err == nil {
		return nil
	}
	if len(f) > maxLooked {
		keys := make([]string, 0, len(f))
		for k := range f {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if !f[keys[i]].Equal(f[keys[j]]) {
				return f[keys[i]].After(f[keys[j]])
			}
			return keys[i] < keys[j]
		})
		for _, k := range keys[maxLooked:] {
			delete(f, k)
		}
	}
	return writeJSON(w.lookedPath(), lookedFile{Projects: f})
}
