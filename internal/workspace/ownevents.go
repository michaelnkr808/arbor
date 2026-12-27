package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	OwnEventsDir = "own-events"
	reportersDir = "reporters"
	ownEventsExt = ".jsonl"
)

func shortHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:16])
}

func (w *Workspace) OwnEventsPath(agent string) string {
	return filepath.Join(w.home, OwnEventsDir, shortHash(agent)+ownEventsExt)
}

func (w *Workspace) OpenOwnEvents(agent string) (string, error) {
	if agent == "" {
		return "", errors.New("an agent with no name can't report its own events")
	}
	if err := w.ensureDirInsideHome(filepath.Join(w.home, OwnEventsDir)); err != nil {
		return "", err
	}
	path := w.OwnEventsPath(agent)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("the events of an earlier run can't be removed: %w", err)
	}
	return path, nil
}

func (w *Workspace) PlaceReporter(k programs.Kind) (string, error) {
	r := k.Reporter()
	if !r.Set() {
		return "", fmt.Errorf("Arbor has nothing to give %s that reports its own events", k.Name)
	}
	all := filepath.Join(w.home, reportersDir)
	dir := filepath.Join(all, k.ID+"-"+shortHash(r.Text))
	for _, folder := range []string{all, dir} {
		if err := w.ensureDirInsideHome(folder); err != nil {
			return "", err
		}
	}
	path := filepath.Join(dir, r.File)
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
		if had, err := os.ReadFile(path); err == nil && string(had) == r.Text {
			return dir, nil
		}
	}
	if err := writeFileAtomic(path, []byte(r.Text)); err != nil {
		return "", err
	}
	return dir, nil
}

func (w *Workspace) PruneOwnEvents(agents []string, cutoff time.Time) int {
	dir := filepath.Join(w.home, OwnEventsDir)
	if w.checkDirInsideHome(dir) != nil {
		return 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	keep := map[string]bool{}
	for _, a := range agents {
		keep[shortHash(a)] = true
	}
	removed := 0
	for _, e := range entries {
		name, ok := strings.CutSuffix(strings.TrimSuffix(e.Name(), ".new"), ownEventsExt)
		if !ok || keep[name] || !e.Type().IsRegular() {
			continue
		}
		if info, err := e.Info(); err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		if os.Remove(filepath.Join(dir, e.Name())) == nil {
			removed++
		}
	}
	return removed
}
