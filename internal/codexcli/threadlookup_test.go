package codexcli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// v7ID is a version 7 thread id made at at, numbered n.
func v7ID(at time.Time, n int) string {
	ms := at.UnixMilli()
	return fmt.Sprintf("%08x-%04x-7000-8000-%012x", ms>>16, ms&0xffff, n)
}

// reads counts the folders the look-up lists and the files it opens.
type reads struct {
	mu    sync.Mutex
	dirs  []string
	files []string
}

func countReads(t *testing.T) *reads {
	t.Helper()
	r := &reads{}
	oldDir, oldOpen := readDir, openThreadFile
	readDir = func(name string) ([]os.DirEntry, error) {
		r.mu.Lock()
		r.dirs = append(r.dirs, name)
		r.mu.Unlock()
		return oldDir(name)
	}
	openThreadFile = func(name string) (*os.File, error) {
		r.mu.Lock()
		r.files = append(r.files, name)
		r.mu.Unlock()
		return oldOpen(name)
	}
	t.Cleanup(func() { readDir, openThreadFile = oldDir, oldOpen })
	return r
}

func (r *reads) reset() {
	r.mu.Lock()
	r.dirs, r.files = nil, nil
	r.mu.Unlock()
}

func dayFile(t *testing.T, home string, day time.Time, id, meta string) string {
	t.Helper()
	dir := filepath.Join(home, "sessions", day.Format("2006"), day.Format("01"), day.Format("02"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-"+day.Format("2006-01-02T15-04-05")+"-"+id+".jsonl")
	line := `{"type":"session_meta","payload":{"id":"` + id + `",` + meta + `}}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheLookUpReadsOnlyTheDaysOfTheReportedIdsAndRemembers(t *testing.T) {
	home, dir := t.TempDir(), "/w/proj"
	meta := `"cwd":"/w/proj","originator":"codex-tui","source":"cli","timestamp":"2026-12-13T16:49:31Z"`
	old := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := range 400 {
		dayFile(t, home, old.Add(time.Duration(i)*36*time.Hour), v7ID(old.Add(time.Duration(i)*36*time.Hour), i), meta)
	}
	today := time.Date(2026, 12, 13, 16, 49, 31, 0, time.UTC)
	main := v7ID(today, 1)
	mainPath := dayFile(t, home, today, main, meta)
	for i := range 50 {
		dayFile(t, home, today, v7ID(today, 100+i), meta)
	}
	title := v7ID(today.Add(5*time.Second), 2)
	r := countReads(t)
	now := time.Now()
	reported := []Reported{{ID: title, At: now.Add(-2 * time.Minute)}, {ID: main, At: now.Add(-2 * time.Minute)}}
	if got := AgentConversation(home, dir, reported); got != main {
		t.Fatalf("took %q, want %q", got, main)
	}
	from := filepath.Join(home, "sessions", "2026", "12", "12")
	for _, d := range r.dirs {
		if rel, _ := filepath.Rel(filepath.Join(home, "sessions"), d); strings.Count(rel, string(filepath.Separator)) == 2 && d < from {
			t.Errorf("listed the old day folder %s", rel)
		}
		if strings.Contains(d, string(filepath.Separator)+"2024") || strings.Contains(d, string(filepath.Separator)+"2025") {
			t.Errorf("listed the old folder %s", d)
		}
	}
	if len(r.files) != 1 || r.files[0] != mainPath {
		t.Errorf("opened %v, want only %s", r.files, mainPath)
	}

	r.reset()
	for range 5 {
		if got := AgentConversation(home, dir, reported); got != main {
			t.Fatalf("again: %q", got)
		}
	}
	if len(r.dirs) != 0 || len(r.files) != 0 {
		t.Errorf("polls after the first listed %v and opened %v", r.dirs, r.files)
	}

	fresh := v7ID(today.Add(time.Minute), 3)
	r.reset()
	AgentConversation(home, dir, []Reported{{ID: fresh, At: now}})
	AgentConversation(home, dir, []Reported{{ID: fresh, At: now}})
	if len(r.dirs) == 0 {
		t.Error("an id reported just now is not looked for again while its file may still come")
	}
	for _, d := range r.dirs {
		if strings.Contains(d, string(filepath.Separator)+"2024") || strings.Contains(d, string(filepath.Separator)+"2025") {
			t.Errorf("listed the old folder %s", d)
		}
	}
}

func TestAFoundFileThatIsGoneIsLookedForAgain(t *testing.T) {
	home, dir := t.TempDir(), "/w/proj"
	meta := `"cwd":"/w/proj","originator":"codex-tui","source":"cli","timestamp":"2026-12-13T16:49:31Z"`
	today := time.Date(2026, 12, 13, 16, 49, 31, 0, time.UTC)
	id := v7ID(today, 7)
	path := dayFile(t, home, today, id, meta)
	if !Kept(home, id, dir) {
		t.Fatal("not kept")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if Kept(home, id, dir) {
		t.Error("a removed file still counts")
	}
	moved := dayFile(t, home, today.Add(time.Hour), id, meta)
	if !Kept(home, id, dir) {
		t.Errorf("the file at %s is not found", moved)
	}
}

func TestFileIDReadsCodexsNames(t *testing.T) {
	for name, want := range map[string]string{
		"rollout-2026-12-13T16-49-31-019b1a2c-0000-7000-8000-00000000000a.jsonl":                                      "019b1a2c-0000-7000-8000-00000000000a",
		"rollout-2026-12-13T16-49-31-019b1a2c-0000-7000-8000-00000000000a_019b1a2c-0009-7000-8000-00000000000f.jsonl": "019b1a2c-0000-7000-8000-00000000000a",
		"rollout-2026-12-13T16-49-31-019b1a2c-0000-7000-8000-00000000000a.jsonl.zst":                                  "",
		"rollout-2026-12-13T16-49-31.jsonl":                                                                           "",
		"notes.jsonl":                                                                                                 "",
	} {
		if got := fileID(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
