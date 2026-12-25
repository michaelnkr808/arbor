package agentsview

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestGrokAndAntigravityRowsHaveTheirLastWords(t *testing.T) {
	const id = "5b6c7d8e-4444-4abc-9def-0123456789ab"
	home := t.TempDir()
	copyInto(t, "../tokens/testdata/grok-session.sqlite", tokens.GrokSessionFile(tokens.GrokUsageFile(home, id)))
	copyInto(t, "../tokens/testdata/antigravity_said.db", filepath.Join(agycli.Home(home), "conversations", agyConvID+".db"))
	agyLast(t, home, map[string]string{"/work/d": agyConvID})
	convs := map[string]string{"gk": id, "ag": agyConvID}
	basic := []CodexPane{{Name: "gk", Path: "/work/g", Runtime: "grok"}, {Name: "ag", Path: "/work/d", Runtime: "agy"}}
	cache := &tokens.Cache{}
	figs := readPrograms(cache, programTargets(home, nil, basic, func(s string) string { return convs[s] }, nil))
	last := mergeProgramLast(figs, nil)
	at := lastTimes(cache, nil, last, figs)
	gk, ag := programs.ByID(programs.IDGrok).RowKey("gk"), programs.ByID(programs.IDAntigravity).RowKey("ag")
	if last[gk] != "The basket page adds up again. Next I test the discount." || !at[gk].IsZero() {
		t.Errorf("Grok Build: %q at %v", last[gk], at[gk])
	}
	if last[ag] != "I renamed the setting. The tests pass." || !at[ag].Equal(time.Unix(1800000004, 500000000)) {
		t.Errorf("Antigravity: %q at %v", last[ag], at[ag])
	}
	into := map[string]tokens.Figure{}
	mergePrograms(figs, into, map[string]string{})
	if _, ok := into[gk]; ok {
		t.Errorf("a session with no usage yet got a figure: %+v", into[gk])
	}
}

func TestAWorkersWordsAreReadAgainOnlyWhenItsFileChanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-a.jsonl")
	said := func(text string) string {
		return `{"type":"assistant","timestamp":"2026-12-23T10:00:00.000Z","message":{"id":"a","content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
	}
	stamp := time.Now().Add(-time.Hour)
	put := func(text string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(said(text)), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	cache := &tokens.Cache{}
	read := func() WorkerSaid {
		return ReadWorkersSaid(cache, map[string]string{"w": path, "gone": path + ".x"})["w"]
	}
	put("First words.", stamp)
	if got := read(); got.Text != "First words." || !got.At.Equal(time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("%+v", got)
	}
	put("Other words.", stamp)
	if got := read(); got.Text != "First words." {
		t.Errorf("a file with the same size and time was read again: %+v", got)
	}
	put("Other words.", stamp.Add(time.Minute))
	if got := read(); got.Text != "Other words." {
		t.Errorf("a changed file kept its old words: %+v", got)
	}
}
