package agentsview

import (
	"os"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/tokens"
)

type modelCache struct {
	mu    sync.Mutex
	files map[string]modelEntry
}

type modelEntry struct {
	size  int64
	mod   time.Time
	model string
	at    time.Time
}

func (c *modelCache) model(path string) (string, time.Time) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return "", time.Time{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.files[path]; ok && e.size == st.Size() && e.mod.Equal(st.ModTime()) {
		return e.model, e.at
	}
	name, at := transcriptModelAt(path)
	if e, ok := c.files[path]; ok && name == "" {
		name, at = e.model, e.at
	}
	if c.files == nil {
		c.files = map[string]modelEntry{}
	}
	c.files[path] = modelEntry{size: st.Size(), mod: st.ModTime(), model: name, at: at}
	return name, at
}

func (c *modelCache) keep(paths map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for p := range c.files {
		if !paths[p] {
			delete(c.files, p)
		}
	}
}

func readModels(cache *modelCache, paths *tokens.Cache, targets []tokenTarget) map[string]string {
	out, _ := readModelsAt(cache, paths, targets)
	return out
}

func readModelsAt(cache *modelCache, paths *tokens.Cache, targets []tokenTarget) (map[string]string, map[string]time.Time) {
	out, times := map[string]string{}, map[string]time.Time{}
	seen := map[string]bool{}
	for _, t := range targets {
		path := paths.Path(t.Key, t.Path)
		if path == "" {
			continue
		}
		seen[path] = true
		if name, at := cache.model(path); name != "" {
			out[t.Key], times[t.Key] = name, at
		}
	}
	cache.keep(seen)
	return out, times
}
