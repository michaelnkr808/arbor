package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// The outside check's small files in the Arbor home.
//
// The idea in plain words: every agent here is Claude, so Arbor asks Codex for
// a second opinion in two places, within a daily cap (internal/outsidecheck).
// The cap is a count that resets at local midnight and is shared by every
// Arbor window, so it lives in one small file (outside-check.json) changed
// under a lock. The same file remembers which pull-request head commits were
// already reviewed (one review per head, ever) and which projects had their
// decisions log read today. What Codex answered about a decisions log is kept
// in a second file (codex-reads.json), bounded, and only ever shown in the
// inbox. Nothing here leaves the Arbor home.

// The files' names in the Arbor home.
const (
	OutsideCheckFile = "outside-check.json"
	CodexReadsFile   = "codex-reads.json"
)

// The bounds that keep the files small.
const (
	maxOutsideReviewed = 500
	maxCodexReads      = 50
	// MaxCodexAnswer is how much of Codex's answer is kept (bytes).
	MaxCodexAnswer = 16 << 10
)

// ErrOutsideBusy means another window held a file's lock too long.
var ErrOutsideBusy = errors.New(OutsideCheckFile + " is being changed by another Arbor window")

type outsideFile struct {
	// Day is the local date (2006-01-02) Count counts for.
	Day   string `json:"day"`
	Count int    `json:"count"`
	// Reviewed is when each head commit's review was claimed, by key.
	Reviewed map[string]time.Time `json:"reviewed,omitempty"`
	// Reads is the day each project's decisions log was read, by project id.
	Reads map[string]string `json:"reads,omitempty"`
}

func outsideDay(now time.Time) string { return now.Local().Format("2006-01-02") }

func (w *Workspace) outsidePath() string { return filepath.Join(w.home, OutsideCheckFile) }

// readOutside reads the file; a missing or damaged one is empty. The count
// of an earlier day is dropped (the midnight reset).
func (w *Workspace) readOutside(now time.Time) outsideFile {
	var f outsideFile
	if _, err := readJSON(w.outsidePath(), &f); err != nil {
		f = outsideFile{}
	}
	if f.Day != outsideDay(now) {
		f.Day, f.Count, f.Reads = outsideDay(now), 0, nil
	}
	if f.Reviewed == nil {
		f.Reviewed = map[string]time.Time{}
	}
	return f
}

// OutsideUsed is how many Codex checks were taken today.
func (w *Workspace) OutsideUsed(now time.Time) int { return w.readOutside(now).Count }

// changeOutside reads the file fresh under its lock, lets change edit it, and
// writes it back atomically.
func (w *Workspace) changeOutside(now time.Time, change func(*outsideFile)) error {
	if err := w.checkDirInsideHome(w.home); err != nil {
		return err
	}
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return err
	}
	lock, err := flockFor(w.outsidePath()+".lock", 3*time.Second, ErrOutsideBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	f := w.readOutside(now)
	change(&f)
	if len(f.Reviewed) > maxOutsideReviewed {
		keys := make([]string, 0, len(f.Reviewed))
		for k := range f.Reviewed {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return f.Reviewed[keys[i]].After(f.Reviewed[keys[j]]) })
		for _, k := range keys[maxOutsideReviewed:] {
			delete(f.Reviewed, k)
		}
	}
	return writeJSON(w.outsidePath(), f)
}

// TakeOutsideCheck takes one of today's Codex checks. It refuses (false) when
// limit are used already; a limit of 0 or less is always refused. used is the
// count afterwards.
func (w *Workspace) TakeOutsideCheck(now time.Time, limit int) (ok bool, used int, err error) {
	err = w.changeOutside(now, func(f *outsideFile) {
		if limit <= 0 || f.Count >= limit {
			used = f.Count
			return
		}
		f.Count++
		ok, used = true, f.Count
	})
	return ok && err == nil, used, err
}

// ClaimOutsideReview records that the pull request head with this key is
// being reviewed. It is false when the key was claimed before: one review per
// head commit, ever (a review that failed is not tried again).
func (w *Workspace) ClaimOutsideReview(key string, now time.Time) (bool, error) {
	claimed := false
	err := w.changeOutside(now, func(f *outsideFile) {
		if _, seen := f.Reviewed[key]; seen {
			return
		}
		f.Reviewed[key] = now.UTC()
		claimed = true
	})
	return claimed && err == nil, err
}

// ReleaseOutsideReview drops the key's claim, so the head can be reviewed
// again: arbor check releases its claim when the checker did not run or the
// comment could not be posted (the automatic review never releases one).
func (w *Workspace) ReleaseOutsideReview(key string, now time.Time) error {
	return w.changeOutside(now, func(f *outsideFile) { delete(f.Reviewed, key) })
}

// OutsideReviewed reports whether the key was claimed already.
func (w *Workspace) OutsideReviewed(key string, now time.Time) bool {
	_, seen := w.readOutside(now).Reviewed[key]
	return seen
}

// DecisionsReadToday reports whether the project's decisions log was read
// today.
func (w *Workspace) DecisionsReadToday(projectID string, now time.Time) bool {
	return w.readOutside(now).Reads[projectID] == outsideDay(now)
}

// The answers of TakeDecisionsRead.
type ReadTake int

const (
	ReadTaken   ReadTake = iota // the read is yours, and one check was used
	ReadAlready                 // it was read today already
	ReadCapped                  // today's checks are used up
)

// TakeDecisionsRead claims the project's once-a-day decisions-log read and one
// of today's checks together, in one locked step, so two windows never both
// read.
func (w *Workspace) TakeDecisionsRead(projectID string, now time.Time, limit int) (ReadTake, error) {
	out := ReadAlready
	err := w.changeOutside(now, func(f *outsideFile) {
		switch {
		case f.Reads[projectID] == outsideDay(now):
			out = ReadAlready
		case limit <= 0 || f.Count >= limit:
			out = ReadCapped
		default:
			if f.Reads == nil {
				f.Reads = map[string]string{}
			}
			f.Reads[projectID] = outsideDay(now)
			f.Count++
			out = ReadTaken
		}
	})
	if err != nil {
		return ReadCapped, err
	}
	return out, nil
}

// ---- what Codex said about a decisions log ----

// CodexRead is Codex's answer about one project's decisions log.
type CodexRead struct {
	At    time.Time `json:"at"`
	Lead  string    `json:"lead"`
	Log   string    `json:"log,omitempty"` // the log file's name
	Count int       `json:"count"`         // how many decisions it questioned; 0 when it said NONE
	// Answer is Codex's answer, kept only when it questioned something.
	Answer string `json:"answer,omitempty"`
}

type codexReadsFile struct {
	Projects map[string]CodexRead `json:"projects"`
}

func (w *Workspace) codexReadsPath() string { return filepath.Join(w.home, CodexReadsFile) }

// CodexReads reads the answers, by project id. A missing file is none.
func (w *Workspace) CodexReads() (map[string]CodexRead, error) {
	var f codexReadsFile
	if _, err := readJSON(w.codexReadsPath(), &f); err != nil {
		return map[string]CodexRead{}, err
	}
	if f.Projects == nil {
		f.Projects = map[string]CodexRead{}
	}
	return f.Projects, nil
}

// SaveCodexRead keeps the answer for a project (the answer cut to
// MaxCodexAnswer bytes). An answer of NONE (Count 0) replaces an earlier one,
// so its flag goes away.
func (w *Workspace) SaveCodexRead(projectID string, r CodexRead) error {
	if err := w.checkDirInsideHome(w.home); err != nil {
		return err
	}
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return err
	}
	lock, err := flockFor(w.codexReadsPath()+".lock", 3*time.Second, ErrOutsideBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	all, err := w.CodexReads()
	if err != nil {
		all = map[string]CodexRead{}
	}
	if len(r.Answer) > MaxCodexAnswer {
		r.Answer = r.Answer[:MaxCodexAnswer]
	}
	r.At = r.At.UTC()
	all[projectID] = r
	if len(all) > maxCodexReads {
		keys := make([]string, 0, len(all))
		for k := range all {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return all[keys[i]].At.After(all[keys[j]].At) })
		for _, k := range keys[maxCodexReads:] {
			delete(all, k)
		}
	}
	return writeJSON(w.codexReadsPath(), codexReadsFile{Projects: all})
}
