package workspace

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// How an agent's run ended, as written in a history record.
const (
	EndedFinished = "finished" // it finished its work (working to idle, or done)
	EndedStopped  = "stopped"  // the owner stopped it from Arbor
	EndedVanished = "vanished" // its session ended or left the list some other way
	EndedFailed   = "failed"   // its session ended with an error
)

// HistoryRecord is one finished agent run. It holds names, times and counts
// only: never the agent's screen, never a review's findings.
type HistoryRecord struct {
	Name         string    `json:"name"`
	Conversation string    `json:"conversation,omitempty"`
	ProjectID    string    `json:"project_id,omitempty"`
	Project      string    `json:"project,omitempty"`
	Runtime      string    `json:"runtime,omitempty"` // the program's runtime word: "claude", "codex", "opencode", "grok"...
	Tmux         string    `json:"tmux,omitempty"`
	Started      time.Time `json:"started,omitzero"`
	Ended        time.Time `json:"ended"`
	Branch       string    `json:"branch,omitempty"` // only for an agent in a worktree
	Files        int       `json:"files"`            // changed files; -1 when they could not be counted
	Verdict      string    `json:"verdict,omitempty"`
	HowItEnded   string    `json:"how"` // EndedFinished, EndedStopped, EndedVanished or EndedFailed
}

// Limits on reading a day: the longest line and the most records returned
// (the newest ones).
const (
	maxHistoryLine    = 64 << 10
	maxHistoryRecords = 1000
)

func (w *Workspace) historyDir() string { return filepath.Join(w.home, "history") }

// clean puts every text field through the one-line cleaner the log uses.
func (r HistoryRecord) clean() HistoryRecord {
	r.Name, r.Conversation = oneLine(r.Name), oneLine(r.Conversation)
	r.ProjectID, r.Project = oneLine(r.ProjectID), oneLine(r.Project)
	r.Runtime, r.Branch, r.Tmux = oneLine(r.Runtime), oneLine(r.Branch), oneLine(r.Tmux)
	r.Verdict, r.HowItEnded = oneLine(r.Verdict), oneLine(r.HowItEnded)
	return r
}

// AppendHistory adds one record, as one JSON line, to the history file of the
// day it ended (<home>/history/<date>.jsonl). The line is written with one append, so
// another Arbor window can't lose it.
func (w *Workspace) AppendHistory(rec HistoryRecord) error {
	line, err := json.Marshal(rec.clean())
	if err != nil {
		return fmt.Errorf("encode history record: %w", err)
	}
	return appendLine(filepath.Join(w.historyDir(), w.historyDay(rec)+".jsonl"), string(line)+"\n")
}

func (w *Workspace) historyDay(rec HistoryRecord) string {
	day := rec.Ended // the file is the day the agent ended, even just before midnight
	if day.IsZero() {
		day = w.now()
	}
	return day.Format(DayLayout)
}

var errHistoryBusy = errors.New("the history is busy in another Arbor window")

func (w *Workspace) AppendHistoryOnce(rec HistoryRecord, since time.Time) (written bool, err error) {
	if rec.Started.IsZero() {
		return true, w.AppendHistory(rec)
	}
	if err := os.MkdirAll(w.historyDir(), dirMode); err != nil {
		return false, fmt.Errorf("create history folder: %w", err)
	}
	lock, err := flockFor(filepath.Join(w.historyDir(), "history.lock"), 3*time.Second, errHistoryBusy)
	if err != nil {
		return true, w.AppendHistory(rec)
	}
	defer lock.Release()
	day, err := time.Parse(DayLayout, w.historyDay(rec))
	if err != nil {
		return true, w.AppendHistory(rec)
	}
	var recs []HistoryRecord
	for n := -1; n <= 1; n++ {
		near, _ := w.ReadHistory(day.AddDate(0, 0, n).Format(DayLayout))
		recs = append(recs, near...)
	}
	want := rec.clean()
	for _, r := range recs {
		if r.Name == want.Name && r.Conversation == want.Conversation && r.Started.Equal(want.Started) && r.Ended.After(since) {
			return false, nil
		}
	}
	return true, w.AppendHistory(rec)
}

// ReadHistory returns one day's records (day is YYYY-MM-DD), newest first. A
// line that is not a record is skipped, and a day with no file has no records.
func (w *Workspace) ReadHistory(day string) ([]HistoryRecord, error) {
	if _, err := time.Parse(DayLayout, day); err != nil {
		return nil, fmt.Errorf("bad day %q, want YYYY-MM-DD", day)
	}
	f, err := os.Open(filepath.Join(w.historyDir(), day+".jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	defer f.Close()
	var recs []HistoryRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 4096), maxHistoryLine)
	for sc.Scan() {
		var rec HistoryRecord
		if json.Unmarshal(sc.Bytes(), &rec) == nil && rec.Name != "" {
			recs = append(recs, rec)
		}
	}
	// A line longer than the buffer ends the scan; what was read is kept.
	// Newest first: reverse the file order, then a stable sort by end time.
	slices.Reverse(recs)
	slices.SortStableFunc(recs, func(a, b HistoryRecord) int { return b.Ended.Compare(a.Ended) })
	return recs[:min(len(recs), maxHistoryRecords)], nil
}
