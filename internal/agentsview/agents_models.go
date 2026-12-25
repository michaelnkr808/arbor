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
	set   setModel
}

type setModel struct {
	name string
	at   time.Time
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
	set := transcriptSetModel(path)
	if e, ok := c.files[path]; ok && set.name == "" {
		set = e.set
	}
	if e, ok := c.files[path]; ok && name == "" {
		name, at = e.model, e.at
	}
	if c.files == nil {
		c.files = map[string]modelEntry{}
	}
	c.files[path] = modelEntry{size: st.Size(), mod: st.ModTime(), model: name, at: at, set: set}
	return name, at
}

func (c *modelCache) last(path string) (string, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.files[path]
	return e.model, e.at
}

func (c *modelCache) setBy(paths *tokens.Cache, targets []tokenTarget) map[string]setModel {
	out := map[string]setModel{}
	for _, t := range targets {
		path := t.Last
		if !t.Later {
			path = t.path(paths)
		}
		c.mu.Lock()
		if e, ok := c.files[path]; ok && !t.Codex {
			out[t.Key] = e.set
		}
		c.mu.Unlock()
	}
	return out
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
		if t.Later {
			seen[t.Last] = true
			if name, at := cache.last(t.Last); t.Had && name != "" {
				out[t.Key], times[t.Key] = name, at
			}
			continue
		}
		path := t.path(paths)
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
