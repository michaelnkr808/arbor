package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	PipelineLayoutFile = "pipeline-layout.json"
	ProjectOrderFile   = "project-order.json"
)

const (
	maxLayoutBoxes = 500
	maxLayoutBytes = 64 << 10
)

type layoutFile struct {
	Order []string `json:"order"`
}

func layoutProjectID(id string) bool {
	return id != "" && len(id) <= 200 && id != "." && id != ".." && filepath.Base(id) == id &&
		!strings.ContainsAny(id, "\x00\n\r/\\")
}

func (w *Workspace) PipelineLayoutPath(projectID string) string {
	return filepath.Join(w.projectDir(projectID), PipelineLayoutFile)
}

func (w *Workspace) ProjectOrderPath() string { return filepath.Join(w.home, ProjectOrderFile) }

func (w *Workspace) ReadPipelineOrder(projectID string) ([]string, error) {
	if !layoutProjectID(projectID) {
		return nil, nil
	}
	return readOrderFile(w.PipelineLayoutPath(projectID))
}

func (w *Workspace) ReadProjectOrder() ([]string, error) { return readOrderFile(w.ProjectOrderPath()) }

func readOrderFile(path string) ([]string, error) {
	name := filepath.Base(path)
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxLayoutBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if len(data) > maxLayoutBytes {
		return nil, fmt.Errorf("%s is damaged: bigger than %d bytes", name, maxLayoutBytes)
	}
	var got layoutFile
	if err := json.Unmarshal(data, &got); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", name, err)
	}
	return cleanOrder(got.Order), nil
}

func cleanOrder(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range in {
		if lookedID(id) && !seen[id] && len(out) < maxLayoutBoxes {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func (w *Workspace) UpdatePipelineOrder(projectID string, change func([]string) []string) ([]string, error) {
	if !layoutProjectID(projectID) {
		return nil, errors.New("this board has no project folder to keep its layout in")
	}
	return w.updateOrderFile(w.PipelineLayoutPath(projectID), change)
}

func (w *Workspace) UpdateProjectOrder(change func([]string) []string) ([]string, error) {
	return w.updateOrderFile(w.ProjectOrderPath(), change)
}

func (w *Workspace) updateOrderFile(path string, change func([]string) []string) ([]string, error) {
	if err := w.ensureDirInsideHome(filepath.Dir(path)); err != nil {
		return nil, err
	}
	lock, err := flockWait(path + ".lock")
	if errors.Is(err, ErrLockBusy) {
		return nil, errors.New("the layout file is busy in another Arbor window, try again")
	}
	if err != nil {
		return nil, err
	}
	defer lock.Release()
	old, err := readOrderFile(path)
	if err != nil {
		old = nil
	}
	next := cleanOrder(change(slices.Clone(old)))
	if next == nil {
		next = []string{}
	}
	if err == nil && slices.Equal(next, old) {
		return next, nil
	}
	if err := writeJSON(path, layoutFile{Order: next}); err != nil {
		return nil, err
	}
	return next, nil
}

type OrderPlaces map[string]int

func PlacesOf(order []string) OrderPlaces {
	out := make(OrderPlaces, len(order))
	for i, name := range order {
		if _, ok := out[name]; !ok {
			out[name] = i
		}
	}
	return out
}

func (p OrderPlaces) At(names ...string) (int, bool) {
	for _, n := range names {
		if i, ok := p[n]; ok {
			return i, true
		}
	}
	return 0, false
}

func (p OrderPlaces) Before(a, b []string) (before, decided bool) {
	i, oka := p.At(a...)
	j, okb := p.At(b...)
	if oka && okb {
		return i < j, i != j
	}
	return oka, oka != okb
}
