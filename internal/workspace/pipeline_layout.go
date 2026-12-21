package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const PipelineLayoutFile = "pipeline-layout.json"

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

func (w *Workspace) ReadPipelineOrder(projectID string) ([]string, error) {
	if !layoutProjectID(projectID) {
		return nil, nil
	}
	f, err := os.Open(w.PipelineLayoutPath(projectID))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", PipelineLayoutFile, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxLayoutBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", PipelineLayoutFile, err)
	}
	if len(data) > maxLayoutBytes {
		return nil, fmt.Errorf("%s is damaged: bigger than %d bytes", PipelineLayoutFile, maxLayoutBytes)
	}
	var got layoutFile
	if err := json.Unmarshal(data, &got); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", PipelineLayoutFile, err)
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
	if err := w.ensureDirInsideHome(w.projectDir(projectID)); err != nil {
		return nil, err
	}
	lock, err := flockWait(w.PipelineLayoutPath(projectID) + ".lock")
	if errors.Is(err, ErrLockBusy) {
		return nil, errors.New("the layout file is busy in another Arbor window, try again")
	}
	if err != nil {
		return nil, err
	}
	defer lock.Release()
	old, err := w.ReadPipelineOrder(projectID)
	if err != nil {
		old = nil
	}
	next := cleanOrder(change(old))
	if next == nil {
		next = []string{}
	}
	if err := writeJSON(w.PipelineLayoutPath(projectID), layoutFile{Order: next}); err != nil {
		return nil, err
	}
	return next, nil
}
