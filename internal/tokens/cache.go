package tokens

import (
	"os"
	"sync"
	"time"
)

// negativeFor is how long "no file found for this agent" is remembered, so an
// agent whose file cannot be found does not cost a directory walk every poll.
const negativeFor = time.Minute

// Cache remembers the figure of each file by its size and modified time, so a
// file that has not changed is not read again, and the path found for an
// agent. It is safe to use from the poll's goroutine.
type Cache struct {
	mu      sync.Mutex
	files   map[string]cached
	texts   map[string]cachedText
	ups     map[string]cachedUp
	paths   map[string]foundPath
	stamped map[string]cachedStamp
	turns   map[string]turns
}

type cached struct {
	size int64
	mod  time.Time
	fig  Figure
	ok   bool
}

type cachedText struct {
	size int64
	mod  time.Time
	text string
	at   time.Time
	ok   bool
}

type cachedUp struct {
	size int64
	mod  time.Time
	up   CatchUp
	ok   bool
}

type foundPath struct {
	path string
	at   time.Time
}

// Figure returns the figure of the file at path, reading it only when its size
// or modified time changed since the last call. read is ReadClaude or ReadCodex.
func (c *Cache) Figure(path string, read func(string) (Figure, bool)) (Figure, bool) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return Figure{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.files[path]; ok && e.size == st.Size() && e.mod.Equal(st.ModTime()) {
		return e.fig, e.ok
	}
	fig, ok := read(path)
	if c.files == nil {
		c.files = map[string]cached{}
	}
	c.files[path] = cached{size: st.Size(), mod: st.ModTime(), fig: fig, ok: ok}
	return fig, ok
}

// Text is Figure for a file's last message: the text read is remembered by the
// file's size and modified time. read is LastClaudeText or LastCodexText.
func (c *Cache) Text(path string, read func(string) (string, bool)) (string, bool) {
	text, _, ok := c.Said(path, func(path string) (string, time.Time, bool) {
		text, ok := read(path)
		return text, time.Time{}, ok
	})
	return text, ok
}

func (c *Cache) Said(path string, read func(string) (string, time.Time, bool)) (string, time.Time, bool) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return "", time.Time{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.texts[path]; ok && e.size == st.Size() && e.mod.Equal(st.ModTime()) {
		return e.text, e.at, e.ok
	}
	text, at, ok := read(path)
	if c.texts == nil {
		c.texts = map[string]cachedText{}
	}
	c.texts[path] = cachedText{size: st.Size(), mod: st.ModTime(), text: text, at: at, ok: ok}
	return text, at, ok
}

// CatchUp is Text for a file's recap and handoffs (ReadCatchUp): remembered by
// the file's size and modified time, so an unchanged file is not read again.
func (c *Cache) CatchUp(path string, read func(string) (CatchUp, bool)) (CatchUp, bool) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return CatchUp{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.ups[path]; ok && e.size == st.Size() && e.mod.Equal(st.ModTime()) {
		return e.up, e.ok
	}
	up, ok := read(path)
	if c.ups == nil {
		c.ups = map[string]cachedUp{}
	}
	c.ups[path] = cachedUp{size: st.Size(), mod: st.ModTime(), up: up, ok: ok}
	return up, ok
}

// Path returns the file for an agent key: the remembered one while it still
// exists, else whatever find says (an empty answer is remembered for a minute).
func (c *Cache) Path(key string, find func() string) string {
	c.mu.Lock()
	p, had := c.paths[key]
	c.mu.Unlock()
	if had {
		if p.path != "" {
			if _, err := os.Stat(p.path); err == nil {
				return p.path
			}
		} else if time.Since(p.at) < negativeFor {
			return ""
		}
	}
	path := find()
	c.mu.Lock()
	if c.paths == nil {
		c.paths = map[string]foundPath{}
	}
	c.paths[key] = foundPath{path: path, at: time.Now()}
	c.mu.Unlock()
	return path
}

// Keep forgets every file and path that is not in the given sets, so the cache
// does not grow with agents that are gone.
func (c *Cache) Keep(paths, keys map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for p := range c.files {
		if !paths[p] {
			delete(c.files, p)
		}
	}
	for p := range c.texts {
		if !paths[p] {
			delete(c.texts, p)
		}
	}
	for p := range c.ups {
		if !paths[p] {
			delete(c.ups, p)
		}
	}
	for k := range c.paths {
		if !keys[k] {
			delete(c.paths, k)
		}
	}
}

type cachedStamp struct {
	stamp string
	figs  map[int]Figure
}

func (c *Cache) Stored(key, stamp string, read func() map[int]Figure) map[int]Figure {
	if stamp == "" {
		return nil
	}
	c.mu.Lock()
	e, ok := c.stamped[key]
	c.mu.Unlock()
	if ok && e.stamp == stamp {
		return e.figs
	}
	figs := read()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stamped == nil {
		c.stamped = map[string]cachedStamp{}
	}
	c.stamped[key] = cachedStamp{stamp: stamp, figs: figs}
	return figs
}

func (c *Cache) KeepStored(keys map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.stamped {
		if !keys[k] {
			delete(c.stamped, k)
		}
	}
}
