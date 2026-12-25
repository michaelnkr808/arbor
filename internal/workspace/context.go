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

	"github.com/michaelnkr808/arbor/internal/programs"
)

// How full each agent's context is, as its status line last said.
//
// The idea in plain words: Claude Code hands the status line command (Arbor's
// own, internal/usagehook) the share of the context window the conversation
// uses. The status line saves it here, one tiny file per Claude Code session
// (claude-context/<session id>.json in Arbor's home), so the inbox can flag a
// lead whose context is nearly full. A session's own file is all a save reads
// and writes: no lock, no shared file, so many agents redrawing at once never
// wait on each other. It is written at most every ContextEvery per session
// (judged from that file's own stamp), private (0600 in a 0700 folder) and
// replaced atomically; figures older than ContextKeep are dropped and only
// the newest ContextMax sessions kept. A save that can't be made only costs
// that figure.

// ContextDir is the folder's name in the Arbor home.
const ContextDir = "claude-context"

// The folder's limits.
const (
	ContextEvery   = 30 * time.Second // a session's figure is saved at most this often
	ContextKeep    = 24 * time.Hour   // older files are removed on a later save
	ContextMax     = 200              // the newest this many sessions are kept
	maxContextFile = 4 << 10
)

// ContextFigure is one session's saved figure.
type ContextFigure struct {
	Used   float64   `json:"used"`    // 0 to 1
	SeenAt time.Time `json:"seen_at"` // when the status line said it

	Model   string    `json:"model,omitempty"`
	ModelAt time.Time `json:"model_at,omitzero"`
}

func (w *Workspace) contextDir() string { return filepath.Join(w.home, ContextDir) }

// readContextFile reads one session's file; ok is false when it is missing
// or can't be read.
func readContextFile(path string) (ContextFigure, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxContextFile {
		return ContextFigure{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ContextFigure{}, false
	}
	var f ContextFigure
	if json.Unmarshal(data, &f) != nil {
		return ContextFigure{}, false
	}
	return f, true
}

// ContextFigures reads the saved figures by session id. A missing folder is
// none; a file that can't be read is left out.
func (w *Workspace) ContextFigures() (map[string]ContextFigure, error) {
	out := map[string]ContextFigure{}
	entries, err := os.ReadDir(w.contextDir())
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	for i, e := range entries {
		if i >= 2*ContextMax {
			break
		}
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !safeContextID(id) {
			continue
		}
		if f, ok := readContextFile(filepath.Join(w.contextDir(), e.Name())); ok && !f.SeenAt.IsZero() {
			out[id] = f
		}
	}
	return out, nil
}

// SaveContextFigure saves one session's figure (used from 0 to 1, seen at
// now) unless that session's own file says it was saved less than
// ContextEvery ago. saved says whether it was written. Then it removes the
// files not written for ContextKeep and keeps the newest ContextMax.
func (w *Workspace) SaveContextFigure(sessionID string, used float64, now time.Time) (saved bool, err error) {
	if !safeContextID(sessionID) {
		return false, fmt.Errorf("not a session id: %q", sessionID)
	}
	if used != used || used < 0 { // NaN or negative
		return false, errors.New("not a context figure")
	}
	used = min(used, 1)
	path := filepath.Join(w.contextDir(), sessionID+".json")
	f, ok := readContextFile(path)
	if ok && now.Sub(f.SeenAt) < ContextEvery && !f.SeenAt.After(now.Add(time.Minute)) {
		return false, nil
	}
	f.Used, f.SeenAt = used, now.UTC()
	return w.writeContext(path, f)
}

func (w *Workspace) SaveContextModel(sessionID, model string, now time.Time) (saved bool, err error) {
	if !safeContextID(sessionID) {
		return false, fmt.Errorf("not a session id: %q", sessionID)
	}
	model = strings.TrimSuffix(model, "[1m]")
	if model == "" || CheckProgramModel(programs.IDClaudeCode, model) != "" {
		return false, fmt.Errorf("not a model name: %q", model)
	}
	path := filepath.Join(w.contextDir(), sessionID+".json")
	f, _ := readContextFile(path)
	if f.Model == model || f.ModelAt.After(now) && !f.ModelAt.After(now.Add(time.Minute)) {
		return false, nil
	}
	f.Model, f.ModelAt = model, now.UTC()
	return w.writeContext(path, f)
}

func (w *Workspace) ContextModel(sessionID string) (model string, since time.Time) {
	if w == nil || !safeContextID(sessionID) {
		return "", time.Time{}
	}
	f, _ := readContextFile(filepath.Join(w.contextDir(), sessionID+".json"))
	if f.Model == "" || f.ModelAt.IsZero() || CheckProgramModel(programs.IDClaudeCode, f.Model) != "" {
		return "", time.Time{}
	}
	return f.Model, f.ModelAt
}

func (w *Workspace) writeContext(path string, f ContextFigure) (saved bool, err error) {
	if err := w.checkDirInsideHome(w.home); err != nil {
		return false, err
	}
	if err := os.MkdirAll(w.contextDir(), dirMode); err != nil {
		return false, err
	}
	data, err := json.Marshal(f)
	if err != nil {
		return false, err
	}
	if err := writeFileAtomic(path, data); err != nil {
		return false, err
	}
	w.pruneContext()
	return true, nil
}

// pruneContext removes the session files not written for ContextKeep and all
// but the newest ContextMax. Two status lines pruning at once only remove
// the same files.
func (w *Workspace) pruneContext() {
	entries, err := os.ReadDir(w.contextDir())
	if err != nil {
		return
	}
	type file struct {
		path string
		mod  time.Time
	}
	var files []file
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		path := filepath.Join(w.contextDir(), e.Name())
		if time.Since(info.ModTime()) > ContextKeep {
			_ = os.Remove(path)
			continue
		}
		files = append(files, file{path, info.ModTime()})
	}
	if len(files) <= ContextMax {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	for _, f := range files[ContextMax:] {
		_ = os.Remove(f.path)
	}
}

// safeContextID reports whether id can be a file name of the folder:
// letters, digits and dashes, as a Claude Code session id (a UUID) is.
func safeContextID(id string) bool {
	if id == "" || len(id) > 100 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}
