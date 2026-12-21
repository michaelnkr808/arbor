package codexcli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const tui = `"originator":"codex-tui","source":"cli"`

func writeThread(t *testing.T, home, name, id, cwd, at, extra string) {
	t.Helper()
	day := filepath.Join(home, "sessions", at[:4], at[5:7], at[8:10])
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"` + cwd + `",` + extra + `,"timestamp":"` + at + `"}}` + "\n"
	if err := os.WriteFile(filepath.Join(day, "rollout-"+name+"-"+id+".jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBeganAndInSeeOnlyTheTerminalThreadsOfThatFolderSinceThatTime(t *testing.T) {
	home := t.TempDir()
	dir, other := filepath.Join(t.TempDir(), "wt"), filepath.Join(t.TempDir(), "proj")
	writeThread(t, home, "2026-11-20T09-00-00", "ancient", dir, "2026-11-20T09:00:00.000Z", tui)
	writeThread(t, home, "2026-12-01T09-00-00", "old", dir, "2026-12-01T09:00:00.000Z", tui)
	writeThread(t, home, "2026-12-01T10-05-00", "mine", dir, "2026-12-01T10:05:00.000Z", tui)
	writeThread(t, home, "2026-12-01T10-06-00", "elsewhere", other, "2026-12-01T10:06:00.000Z", tui)
	writeThread(t, home, "2026-12-01T10-07-00", "review", dir, "2026-12-01T10:07:00.000Z", `"originator":"codex_exec","source":"exec"`)
	writeThread(t, home, "2026-12-01T10-08-00", "sub", dir, "2026-12-01T10:08:00.000Z", `"originator":"codex-tui","source":{"subagent":"review"}`)
	since := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	threads := Began(home, since)
	if got := In(threads, dir, since); !slices.Equal(got, []string{"mine"}) {
		t.Errorf("threads %q, want only this agent's own", got)
	}
	writeThread(t, home, "2026-12-01T10-09-00", "second", dir, "2026-12-01T10:09:00.000Z", tui+`,"forked_from_id":"mine"`)
	if got := In(Began(home, since), dir, since); !slices.Equal(got, []string{"second", "mine"}) {
		t.Errorf("threads %q, want both, newest first", got)
	}
	if got := In(Began(home, since), dir, since.Add(5*time.Minute+time.Second)); !slices.Equal(got, []string{"second"}) {
		t.Errorf("a later start: %q", got)
	}
	if got := Began(home, time.Time{}); got != nil {
		t.Errorf("no start time, threads %v", got)
	}
}

func TestStandingOfTakesEveryThreadOfTheFolderSinceTheSessionBegan(t *testing.T) {
	home := t.TempDir()
	dir, other := filepath.Join(t.TempDir(), "wt"), filepath.Join(t.TempDir(), "proj")
	began := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	writeThread(t, home, "2026-12-01T09-00-00", "before", dir, "2026-12-01T09:00:00.000Z", tui)
	writeThread(t, home, "2026-12-01T10-05-00", "mine", dir, "2026-12-01T10:05:00.000Z", tui)
	writeThread(t, home, "2026-12-01T10-06-00", "elsewhere", other, "2026-12-01T10:06:00.000Z", tui)
	writeThread(t, home, "2026-12-01T10-07-00", "run", dir, "2026-12-01T10:07:00.000Z", `"originator":"codex_exec","source":"exec"`)
	for i := 0; i < maxNewest+5; i++ {
		writeThread(t, home, "2026-12-02T10-00-00", "filler-"+string(rune('a'+i%26))+string(rune('a'+i/26)), other, "2026-12-02T10:00:00.000Z", tui)
	}
	cases := []struct {
		id, dir string
		since   time.Time
		want    Standing
	}{
		{"mine", dir, began, Alone},
		{"mine", other, began, Missing},
		{"run", dir, began, Missing},
		{"gone", dir, began, Missing},
		{"", dir, began, Missing},
		{"../mine", dir, began, Missing},
		{"before", dir, began, NotAlone},
		{"mine", dir, time.Time{}, NotAlone},
		{"before", dir, began.Add(-2 * time.Hour), NotAlone},
	}
	for _, c := range cases {
		if got := StandingOf(home, c.id, c.dir, c.since); got != c.want {
			t.Errorf("%q in %s since %v: %v, want %v", c.id, c.dir, c.since, got, c.want)
		}
	}
	writeThread(t, home, "2026-12-01T10-02-00", "earlier-than-mine", dir, "2026-12-01T10:02:00.000Z", tui)
	if got := StandingOf(home, "mine", dir, began); got != NotAlone {
		t.Errorf("a thread that began after the session but before the stored one: %v", got)
	}
	if got := StandingOf(home, "earlier-than-mine", dir, began); got != NotAlone {
		t.Errorf("a thread that began after the stored one: %v", got)
	}
}

func TestStandingOfCountsAThreadWithNoStartTime(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(t.TempDir(), "wt")
	began := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	writeThread(t, home, "2026-12-01T10-05-00", "mine", dir, "2026-12-01T10:05:00.000Z", tui)
	if err := os.WriteFile(filepath.Join(home, "sessions", "2026", "12", "01", "rollout-2026-12-01T10-05-30-renamed.jsonl"),
		[]byte(`{"type":"session_meta","payload":{"id":"untimed","cwd":"`+dir+`",`+tui+`}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := StandingOf(home, "mine", dir, began); got != NotAlone {
		t.Errorf("an untimed thread in the folder: %v", got)
	}
	if got := StandingOf(home, "untimed", dir, began); got != NotAlone {
		t.Errorf("found by its first line, beside another: %v", got)
	}
}

func TestRefusalSaysWhy(t *testing.T) {
	if Alone.Refusal("Codex", "t-1") != "" {
		t.Error("alone refused")
	}
	if got := NotAlone.Refusal("Codex", "t-1"); got != "Arbor can no longer tell which Codex conversation is this agent's: its worktree no longer holds that one alone since the agent started, so it resumes none" {
		t.Errorf("not alone: %q", got)
	}
	if got := Missing.Refusal("Codex", "t-1"); got != "Arbor can't find Codex's conversation t-1 in this agent's folder, so it will not resume it" {
		t.Errorf("missing: %q", got)
	}
}

func TestBeforeSkipsOnlyEarlierDays(t *testing.T) {
	for rel, want := range map[string]bool{"2026": false, "2025": true, "2026/11": true, "2026/12": false, "2026/12/01": false, "2026/11/30": true, "2026/12/02": false, "notes": false} {
		if got := before(rel, "2026-12-01"); got != want {
			t.Errorf("%s: %v, want %v", rel, got, want)
		}
	}
}

func TestStandingOfTakesTwoFilesOfOneThreadForOneConversation(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(t.TempDir(), "wt")
	began := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	writeThread(t, home, "2026-12-01T10-05-00", "mine", dir, "2026-12-01T10:05:00.000Z", tui)
	writeThread(t, home, "2026-12-01T11-30-00", "mine", dir, "2026-12-01T11:30:00.000Z", tui)
	if got := StandingOf(home, "mine", dir, began); got != Alone {
		t.Errorf("one thread in two files: %v, want %v", got, Alone)
	}
}
