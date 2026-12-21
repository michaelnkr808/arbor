package tokens

import (
	"path/filepath"
	"testing"
	"time"
)

const fixtureStart = 1800000000000

func readOne(path, dir string, since time.Time) (Figure, bool) {
	fig, ok := ReadOpenCode(path, []OpenCodeAgent{{Dir: dir, Since: since}})[0]
	return fig, ok
}

func TestReadOpenCodeTakesTheAgentsSession(t *testing.T) {
	since := time.UnixMilli(fixtureStart)
	fig, ok := readOne("testdata/opencode.db", "/work/a", since)
	if !ok {
		t.Fatal("no figure")
	}
	if fig.Tokens != 1100+210+20+11000+30 {
		t.Errorf("context = %d, want the last answer with usage as OpenCode sums it", fig.Tokens)
	}
	if fig.Model != "opencode/big-pickle" || !fig.LastActive.Equal(time.UnixMilli(fixtureStart+60000)) {
		t.Errorf("model %q at %v", fig.Model, fig.LastActive)
	}
	want := Spent{In: 9100, Out: 410, Reasoning: 60, CacheRead: 12000, CacheWrite: 30, Cost: 0.0123}
	if fig.Spent != want {
		t.Errorf("spent = %+v, want %+v", fig.Spent, want)
	}
	if fig.Text() != "12k" || fig.Cold(time.Now()) {
		t.Errorf("row shows %q, cold %v", fig.Text(), fig.Cold(time.Now()))
	}
	if fig, ok := readOne("testdata/opencode.db", "/work/a/", since.Add(-time.Hour)); !ok || fig.Spent.In != 9100 {
		t.Errorf("an older session in the folder won over the newest: %+v %v", fig, ok)
	}
	if fig, ok := readOne("testdata/opencode.db", "/work/b", since); !ok || fig.Tokens != 880 {
		t.Errorf("another folder: %+v %v", fig, ok)
	}
}

func TestReadOpenCodeTakesNothingItCannotTie(t *testing.T) {
	for _, c := range []struct {
		why   string
		dir   string
		since time.Time
	}{
		{"only sessions without an answer, a parent or a live record began after the start", "/work/a", time.UnixMilli(fixtureStart + 30000)},
		{"no session in the folder", "/work/c", time.UnixMilli(fixtureStart)},
		{"no start time", "/work/a", time.Time{}},
		{"no folder", "", time.UnixMilli(fixtureStart)},
	} {
		if fig, ok := readOne("testdata/opencode.db", c.dir, c.since); ok {
			t.Errorf("%s: %+v", c.why, fig)
		}
	}
	if _, ok := readOne(filepath.Join(t.TempDir(), "none.db"), "/work/a", time.UnixMilli(fixtureStart)); ok {
		t.Error("a missing database gave a figure")
	}
}

func TestReadAntigravity(t *testing.T) {
	fig, ok := ReadAntigravity("testdata/antigravity.db")
	if !ok {
		t.Fatal("no figure")
	}
	if fig.Tokens != 64000 || fig.Window != 512000 || fig.Text() != "12%" {
		t.Errorf("context %d of %d shows %q", fig.Tokens, fig.Window, fig.Text())
	}
	if fig.Model != "Test Model (High)" {
		t.Errorf("model %q, want the newest generation's", fig.Model)
	}
	want := Spent{In: 14000, Out: 400, Reasoning: 140, CacheRead: 12000, CacheWrite: 100, Cost: 0.75}
	if fig.Spent != want {
		t.Errorf("spent = %+v, want %+v", fig.Spent, want)
	}
	if !fig.LastActive.Equal(time.Unix(1800000109, 0)) || fig.CacheTTL != 0 || fig.Cold(time.Now()) {
		t.Errorf("last active %v ttl %v", fig.LastActive, fig.CacheTTL)
	}
	if _, ok := ReadAntigravity("testdata/opencode.db"); ok {
		t.Error("another program's file gave a figure")
	}
}

func TestSpentText(t *testing.T) {
	for _, c := range []struct {
		s    Spent
		want string
	}{
		{Spent{}, ""},
		{Spent{In: 9100, Out: 410}, "9k in · 410 out"},
		{Spent{In: 14000, Out: 400, CacheRead: 12000, CacheWrite: 100, Cost: 0.75}, "14k in · 400 out · 12k read from cache · 100 written to cache · $0.75"},
	} {
		if got := c.s.Text(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.s, got, c.want)
		}
	}
}

func TestStoredReadsAgainOnlyWhenTheStampChanges(t *testing.T) {
	var c Cache
	reads := 0
	read := func() map[int]Figure {
		reads++
		return map[int]Figure{0: {Tokens: reads}}
	}
	c.Stored("a", "second", read)
	if figs := c.Stored("a", "second", read); figs[0].Tokens != 1 || reads != 1 {
		t.Errorf("an unchanged stamp read again: %d", reads)
	}
	if figs := c.Stored("a", "first", read); figs[0].Tokens != 2 {
		t.Errorf("a new stamp kept the old figure: %+v", figs)
	}
	if figs := c.Stored("b", "", read); figs != nil || reads != 2 {
		t.Error("an empty stamp was read")
	}
	c.KeepStored(map[string]bool{})
	if c.Stored("a", "first", read); reads != 3 {
		t.Error("KeepStored kept a key it was not given")
	}
}
