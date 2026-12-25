package tokens

import (
	"cmp"
	"os"
	"slices"
	"time"
)

const overdueAfter = 2

type Want struct {
	Key    string
	Who    string
	New    bool
	Always bool
	Idle   bool
	Active int64
}

type Place struct {
	Due bool
	Had bool
}

type place struct {
	who    string
	had    bool
	tried  uint64
	seen   int64
	passed int
}

type turns struct {
	turn   uint64
	places map[string]place
	used   int
}

func (w Want) rank(p place) int {
	moved := p.had && w.Active > 0 && w.Active >= p.seen
	switch {
	case w.Always:
		return 0
	case p.passed >= overdueAfter:
		return 1
	case moved && w.Idle:
		return 2
	case moved:
		return 3
	case w.Idle:
		return 4
	}
	return 5
}

func (c *Cache) Turns(kind string, wants []Want, most int) map[string]Place {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.turns[kind]
	t.turn++
	t.used = 0
	now := time.Now().Unix()
	out, places := map[string]Place{}, map[string]place{}
	var wait []Want
	for _, w := range wants {
		p := t.places[w.Key]
		if p.who != w.Who {
			p = place{who: w.Who}
		}
		if w.New {
			wait = append(wait, w)
		} else {
			p.had, p.seen, p.passed = true, now, 0
			out[w.Key] = Place{Due: true, Had: true}
		}
		places[w.Key] = p
	}
	slices.SortStableFunc(wait, func(a, b Want) int {
		p, q := places[a.Key], places[b.Key]
		return cmp.Or(cmp.Compare(a.rank(p), b.rank(q)), cmp.Compare(p.tried, q.tried))
	})
	for i, w := range wait {
		p := places[w.Key]
		if i < most {
			p.had, p.seen, p.passed, p.tried = true, now, 0, t.turn
			t.used++
		} else {
			p.passed++
		}
		places[w.Key] = p
		out[w.Key] = Place{Due: i < most, Had: p.had}
	}
	t.places = places
	if c.turns == nil {
		c.turns = map[string]turns{}
	}
	c.turns[kind] = t
	return out
}

func (c *Cache) Used(kind string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.turns[kind].used
}

func (c *Cache) NewAt(path string) bool {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.files[path]
	return !ok || e.size != st.Size() || !e.mod.Equal(st.ModTime())
}

func (c *Cache) Found(key string) (path string, looked bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, had := c.paths[key]
	return p.path, had
}

func (c *Cache) NewStamp(key, stamp string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.stamped[key]
	return stamp != "" && (!ok || e.stamp != stamp)
}

func (c *Cache) LastFigure(path string) (Figure, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.files[path]
	return e.fig, e.ok
}

func (c *Cache) LastText(path string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.texts[path]
	return e.text, e.ok
}

func (c *Cache) LastSaidAt(path string) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.texts[path].at
}

func (c *Cache) LastCatchUp(path string) (CatchUp, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.ups[path]
	return e.up, e.ok
}

func (c *Cache) LastStored(key string) map[int]Figure {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stamped[key].figs
}
