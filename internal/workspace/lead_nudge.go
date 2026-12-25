package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"time"
)

// When Arbor last nudged each project's lead about its brief.
//
// The idea in plain words: a lead whose brief has not changed for days while
// it kept working gets one typed line asking it to update the brief, at most
// once a day (internal/app/leadkeep.go). Every Arbor window may try, so the
// record lives in one small file in Arbor's home (lead-nudges.json), changed
// under a lock. The day's nudge is recorded BEFORE anything is typed (the
// claim): a window that types and then can't save still holds the day. A try
// whose typing failed with nothing typed gets one more try after a short
// wait, that day only, and one refused over text in the lead's box is tried
// again until the box is empty; there are never two nudges typed in one day. Arbor
// never edits a brief.

// LeadNudgeFile is the file's name in the Arbor home.
const LeadNudgeFile = "lead-nudges.json"

// maxLeadNudges keeps the file small; the oldest go first.
const maxLeadNudges = 200

// LeadNudge is one lead's record.
type LeadNudge struct {
	// Claimed is when the day's nudge was claimed (before typing).
	Claimed time.Time `json:"claimed,omitempty"`
	// At is when a nudge was typed, and BriefMod the brief's modification
	// time it was about: the inbox's flag says "nudged at" until the brief
	// changes from that.
	At       time.Time `json:"at,omitempty"`
	BriefMod time.Time `json:"brief_mod,omitempty"`
	// Failed is when the day's typing failed with nothing typed; Retried says
	// its one retry was claimed.
	Failed  time.Time `json:"failed,omitempty"`
	Retried bool      `json:"retried,omitempty"`
	Draft   bool      `json:"draft,omitempty"`
}

type leadNudgeFile struct {
	Leads map[string]LeadNudge `json:"leads"`
}

// ErrNudgeBusy means another window held the file's lock too long.
var ErrNudgeBusy = errors.New(LeadNudgeFile + " is being changed by another Arbor window")

// LeadNudgeKey is a lead's key in the file: its project and its plain name
// (the caller passes the name without a -2 suffix tmux added), so a lead that
// came back as name-2 keeps its record.
func LeadNudgeKey(projectID, name string) string { return projectID + "/" + sessionName(name) }

func (w *Workspace) leadNudgePath() string { return filepath.Join(w.home, LeadNudgeFile) }

// LeadNudges reads the records. A missing file is none.
func (w *Workspace) LeadNudges() (map[string]LeadNudge, error) {
	var f leadNudgeFile
	if _, err := readJSON(w.leadNudgePath(), &f); err != nil {
		return map[string]LeadNudge{}, err
	}
	if f.Leads == nil {
		f.Leads = map[string]LeadNudge{}
	}
	return f.Leads, nil
}

// ClaimLeadNudge claims the day's nudge of the lead with this key at now,
// and records the claim before the caller types anything. It is refused when
// a claim was made less than every ago, except once: when that day's typing
// failed with nothing typed (FailLeadNudge) at least retry ago, one retry is
// claimed, and the day is counted from it.
func (w *Workspace) ClaimLeadNudge(key string, now time.Time, every, retry time.Duration) (bool, error) {
	ok := false
	err := w.changeLeadNudges(func(all map[string]LeadNudge) {
		n := all[key]
		recent := !n.Claimed.IsZero() && now.Sub(n.Claimed) < every && !n.Claimed.After(now.Add(time.Minute))
		switch {
		case !recent:
			n = LeadNudge{Claimed: now.UTC(), At: n.At, BriefMod: n.BriefMod}
		case n.At.After(n.Claimed) || n.At.Equal(n.Claimed):
			return // typed today
		case n.Failed.IsZero() || n.Retried || now.Sub(n.Failed) < retry:
			return
		default:
			n.Claimed, n.Retried, n.Draft = now.UTC(), true, false
		}
		ok = true
		all[key] = n
	})
	return ok && err == nil, err
}

// FailLeadNudge records that the claimed nudge was not typed: nothing went
// into the box, so it may be tried once more later that day.
func (w *Workspace) FailLeadNudge(key string, now time.Time) error {
	return w.changeLeadNudges(func(all map[string]LeadNudge) {
		n := all[key]
		n.Failed = now.UTC()
		all[key] = n
	})
}

func (w *Workspace) HoldLeadNudge(key string, now time.Time) error {
	return w.changeLeadNudges(func(all map[string]LeadNudge) {
		n := all[key]
		n.Claimed, n.Failed, n.Retried, n.Draft = now.UTC(), now.UTC(), false, true
		all[key] = n
	})
}

// RecordLeadNudge records that the nudge was typed at now, about the brief as
// it was at briefMod.
func (w *Workspace) RecordLeadNudge(key string, now, briefMod time.Time) error {
	return w.changeLeadNudges(func(all map[string]LeadNudge) {
		n := all[key]
		n.At, n.BriefMod = now.UTC(), briefMod.UTC()
		if n.Claimed.IsZero() || n.Claimed.After(n.At) {
			n.Claimed = n.At
		}
		all[key] = n
	})
}

// changeLeadNudges reads the file fresh under its lock, lets change edit the
// records, and writes them back atomically. A damaged file is replaced.
func (w *Workspace) changeLeadNudges(change func(map[string]LeadNudge)) error {
	if err := w.checkDirInsideHome(w.home); err != nil {
		return err
	}
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return err
	}
	lock, err := flockFor(w.leadNudgePath()+".lock", 3*time.Second, ErrNudgeBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	all, err := w.LeadNudges()
	if err != nil {
		all = map[string]LeadNudge{}
	}
	change(all)
	if len(all) > maxLeadNudges {
		keys := make([]string, 0, len(all))
		for k := range all {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return all[keys[i]].Claimed.After(all[keys[j]].Claimed) })
		for _, k := range keys[maxLeadNudges:] {
			delete(all, k)
		}
	}
	data, err := json.MarshalIndent(leadNudgeFile{Leads: all}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(w.leadNudgePath(), data)
}

// flockFor takes an exclusive lock on the file at path, waiting up to wait for
// another holder; busy is the error when it is still held then.
func flockFor(path string, wait time.Duration, busy error) (*Lock, error) {
	return flockForCtx(context.Background(), path, wait, busy)
}

func flockForCtx(ctx context.Context, path string, wait time.Duration, busy error) (*Lock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	deadline := time.Now().Add(wait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return &Lock{file: f}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, fmt.Errorf("lock %s: %w", path, err)
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, busy
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
}
