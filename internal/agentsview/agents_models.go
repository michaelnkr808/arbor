package agentsview

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

type modelCache struct {
	mu    sync.Mutex
	files map[string]modelEntry
}

type modelEntry struct {
	size int64
	mod  time.Time
	modelAnswer
	set   setModel
	began time.Time
}

type modelOf struct {
	conversation string
	began, read  time.Time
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
		return e.name, e.at
	}
	lines := transcriptTail(path)
	answer, set := lastModelAnswer(lines), lastSetModel(lines)
	if e, ok := c.files[path]; ok && set.name == "" {
		set = e.set
	}
	if e, ok := c.files[path]; ok && answer.name == "" {
		answer = e.modelAnswer
	}
	began := c.files[path].began
	if began.IsZero() {
		began = transcriptBegan(path)
	}
	if c.files == nil {
		c.files = map[string]modelEntry{}
	}
	c.files[path] = modelEntry{size: st.Size(), mod: st.ModTime(), modelAnswer: answer, set: set, began: began}
	return answer.name, answer.at
}

func (c *modelCache) last(path string) (string, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.files[path]
	return e.name, e.at
}

func (c *modelCache) settle(paths *tokens.Cache, targets []tokenTarget, line func(conversation string) (string, time.Time), names map[string]string, times map[string]time.Time) map[string]string {
	said := map[string]string{}
	for _, t := range targets {
		if t.Codex {
			continue
		}
		path := t.Last
		if !t.Later {
			path = t.path(paths)
		}
		if path == "" {
			continue
		}
		c.mu.Lock()
		e := c.files[path]
		c.mu.Unlock()
		var told setModel
		if line != nil {
			told.name, told.at = line(strings.TrimSuffix(filepath.Base(path), ".jsonl"))
		}
		name, at, words := modelNowOf(e.modelAnswer, e.set, told)
		if name != "" {
			names[t.Key], times[t.Key] = name, at
		}
		if words != "" {
			said[t.Key] = words
		}
	}
	return said
}

func modelNowOf(answer modelAnswer, set, told setModel) (name string, at time.Time, said string) {
	k := programs.ByID(programs.IDClaudeCode)
	name, at = answer.name, answer.at
	since := answer.began()
	if told.name != "" && (name == "" || told.at.After(since)) {
		if told.at.After(at) || told.name != name {
			at = told.at
		}
		name, since = told.name, told.at
	}
	if set.name == "" || !set.at.After(since) || modellist.NamesModel(k, set.name, name) {
		return name, at, ""
	}
	if told.name != "" && modellist.ShortName(k, set.name) == "" {
		return name, at, ""
	}
	return name, since, set.name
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

func (c *modelCache) of(paths *tokens.Cache, targets []tokenTarget, read time.Time) map[string]modelOf {
	out := map[string]modelOf{}
	for _, t := range targets {
		if t.Codex {
			continue
		}
		now := modelOf{read: read}
		if !t.Later {
			path := t.path(paths)
			c.mu.Lock()
			if e, ok := c.files[path]; ok {
				now.conversation, now.began = strings.TrimSuffix(filepath.Base(path), ".jsonl"), e.began
			}
			c.mu.Unlock()
		}
		out[t.Key] = now
	}
	return out
}

func transcriptBegan(path string) time.Time {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}
	}
	defer f.Close()
	lines := json.NewDecoder(io.LimitReader(f, 1<<20))
	for {
		var l struct {
			Timestamp time.Time `json:"timestamp"`
		}
		if lines.Decode(&l) != nil {
			return time.Time{}
		}
		if !l.Timestamp.IsZero() {
			return l.Timestamp
		}
	}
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
