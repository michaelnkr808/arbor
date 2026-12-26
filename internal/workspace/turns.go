package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// This file keeps the per-turn timeline (docs/reference/data-files.md): for
// each work tree of a repository, the list of snapshots Arbor took when an
// agent started or ended a turn, and which turn record in the repository's
// turn store holds each one's changes.
//
// The idea in plain words: the store (a bare git repository in Arbor's home,
// reached only through TurnRefs) holds the records, and timeline.json says
// which of them count. One Arbor window, the one holding turns.lock, writes
// both, in an order that lets a crash at any point leave something the next
// start can put right: a capture writes the record's ref before its timeline
// entry, a prune drops timeline entries before their refs, so a ref the
// timeline does not name is always a leftover, and RepairTurns removes it.

// turnsLock is the file lock one Arbor window holds while it is the window
// that captures turns, so the timeline and the store have a single writer.
const turnsLock = "turns.lock"

const (
	turnsDir        = "turns"
	timelineFile    = "timeline.json"
	timelineVersion = 1
	timelineShared  = 2
	timelineTemp    = "timeline-*.tmp"
)

// Retention: a work tree keeps at most TurnsKeepPerTree entries, none older
// than TurnsKeepAge.
const (
	TurnsKeepPerTree = 100
	TurnsKeepAge     = 30 * 24 * time.Hour
)

// staleTempIndexAge is how old a temporary index under <home>/tmp must be
// before RepairTurns' sweep removes it; younger ones may belong to a diff or
// snapshot another window is making right now.
const staleTempIndexAge = time.Hour

// The kinds of timeline entry.
const (
	TurnKindTurn = "turn"
	TurnKindGap  = "gap"
)

// The edges that trigger a snapshot.
const (
	TurnEdgeStart = "start"
	TurnEdgeEnd   = "end"
)

// The attribution words.
const (
	TurnOnly    = "only"
	TurnShared  = "shared"
	TurnUnclear = "unclear"
)

// TurnRefs is what the timeline needs of a repository's turn store: its refs
// (full names, refs/turns/<tree-hash>/<seq>), deleting some, and whether a
// turn record is in the store itself (alternates not consulted).
type TurnRefs interface {
	ListTurnRefs() ([]string, error)
	DeleteTurnRefs(refs []string) error
	HasRecord(commit string) (bool, error)
}

// Timeline is one repository's timeline.json.
type Timeline struct {
	Version int        `json:"version"`
	Trees   []TurnTree `json:"trees"`
}

// TurnTree is one work tree's part of the timeline. Root is the work tree's
// top folder (rev-parse --show-toplevel, links resolved). NextSeq is the
// sequence number the next entry gets; it only goes up while the work tree is
// in the timeline. DropTurnTrees removes a work tree with its counter, and
// its refs after it, so a later timeline of the same folder starts again at 1.
type TurnTree struct {
	Root    string      `json:"root"`
	NextSeq int         `json:"next_seq"`
	Turns   []TurnEntry `json:"turns"`
}

// TurnEntry is one snapshot of a work tree. BaseTree is the tree the capture
// built (the next capture's starting point); Record and Ref are the turn
// record commit and the ref that keeps it, empty when the entry has none.
// Trigger is the edge that took it, Working the agents seen working since the
// snapshot before. Attribution is TurnOnly, TurnShared or TurnUnclear. LeftOut
// lists paths not captured, Incomplete says files changed while being read,
// Notes carries labels such as "state unread for 4 min". Missing is set by
// RepairTurns when the record is no longer in the store.
type TurnEntry struct {
	Seq         int             `json:"seq"`
	At          time.Time       `json:"at"`
	Kind        string          `json:"kind"`
	BaseTree    string          `json:"base_tree"`
	Record      string          `json:"record,omitempty"`
	Ref         string          `json:"ref,omitempty"`
	Trigger     TurnTrigger     `json:"trigger"`
	Working     []string        `json:"working,omitempty"`
	WorkingKeys []string        `json:"working_keys,omitempty"`
	Attribution string          `json:"attribution"`
	LeftOut     []TurnLeftOut   `json:"left_out,omitempty"`
	Incomplete  *TurnIncomplete `json:"incomplete,omitempty"`
	Notes       []string        `json:"notes,omitempty"`
	Missing     bool            `json:"missing,omitempty"`
}

// TurnTrigger is the agent whose start or end of work took a snapshot.
type TurnTrigger struct {
	Agent string `json:"agent"`
	Edge  string `json:"edge"`
}

// TurnLeftOut is a path the capture did not take, and why.
type TurnLeftOut struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// TurnIncomplete says how many files kept changing while the capture read
// them, and over what time.
type TurnIncomplete struct {
	Files int       `json:"files"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// TurnMissing is a retained entry RepairTurns found broken: its record is
// gone from the store (RecordGone), or its ref is (RefGone).
type TurnMissing struct {
	Root       string
	Seq        int
	Record     string
	RecordGone bool
	RefGone    bool
}

// TurnRepair is what RepairTurns found and did.
type TurnRepair struct {
	DeletedRefs []string
	Missing     []TurnMissing
	Undos       []string
}

// TurnUndoRecovery finishes or reports one interrupted undo from its journal
// file, and returns a line saying what it did.
type TurnUndoRecovery func(journal string) (string, error)

// TurnsWriter is the held turns.lock: the right to change timelines and turn
// stores. Its methods run one at a time.
type TurnsWriter struct {
	w    *Workspace
	mu   sync.Mutex
	lock *Lock
}

var (
	errTurnsBusy    = errors.New("another Arbor window captures turns")
	errTurnsNotHeld = errors.New("turns.lock is not held")
	repoIDPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// turnsStep is a test hook: it runs at each named step of a timeline write
// and a prune, and an error from it stops the work right there, as a crash
// would, with nothing cleaned up.
var turnsStep func(step string) error

func turnsAt(step string) error {
	if turnsStep == nil {
		return nil
	}
	return turnsStep(step)
}

// HoldTurnsLock tries once, without waiting, to take turns.lock: true when
// this window now holds it (and captures turns). It is held until Release or
// until the process ends. Another window holding it is not an error.
func (w *Workspace) HoldTurnsLock() (*TurnsWriter, bool, error) {
	lock, err := w.lockHomeFileNow(turnsLock, errTurnsBusy)
	if errors.Is(err, errTurnsBusy) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &TurnsWriter{w: w, lock: lock}, true, nil
}

// Release gives turns.lock back. It is safe to call on nil or twice.
func (t *TurnsWriter) Release() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lock.Release()
	t.lock = nil
}

// TurnsDir is the folder of turn stores and timelines.
func (w *Workspace) TurnsDir() string { return filepath.Join(w.home, turnsDir) }

// TimelinePath is where a repository's timeline.json is (or would be).
func (w *Workspace) TimelinePath(repoID string) string {
	return filepath.Join(w.TurnsDir(), repoID, timelineFile)
}

func checkRepoID(repoID string) error {
	if !repoIDPattern.MatchString(repoID) || strings.HasSuffix(repoID, ".git") {
		return fmt.Errorf("not a turn store id: %q", repoID)
	}
	return nil
}

// TurnRepoIDs lists the repositories that have a timeline folder.
func (w *Workspace) TurnRepoIDs() ([]string, error) {
	entries, err := os.ReadDir(w.TurnsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && checkRepoID(e.Name()) == nil {
			ids = append(ids, e.Name())
		}
	}
	return ids, nil
}

// ReadTimeline reads a repository's timeline. A missing file is an empty
// timeline; a damaged one, or one a newer Arbor wrote, is an error and is
// never written over.
func (w *Workspace) ReadTimeline(repoID string) (Timeline, error) {
	tl := Timeline{Version: timelineVersion}
	if err := checkRepoID(repoID); err != nil {
		return tl, err
	}
	var got sharedTimeline
	ok, err := readJSON(w.TimelinePath(repoID), &got)
	if err != nil || !ok {
		return tl, err
	}
	if got.Version != timelineVersion && got.Version != timelineShared {
		return tl, fmt.Errorf("%s has version %d, which this Arbor does not know", w.TimelinePath(repoID), got.Version)
	}
	full, err := got.expand()
	if err != nil {
		return tl, fmt.Errorf("%s: %w", w.TimelinePath(repoID), err)
	}
	return full, nil
}

func (t *TurnsWriter) held() error {
	if t == nil || t.lock == nil {
		return errTurnsNotHeld
	}
	return nil
}

func (tl *Timeline) tree(root string) *TurnTree {
	for i := range tl.Trees {
		if tl.Trees[i].Root == root {
			return &tl.Trees[i]
		}
	}
	return nil
}

func checkRoot(root string) error {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return fmt.Errorf("not a clean absolute work tree path: %q", root)
	}
	return nil
}

// NextTurnSeq is the sequence number the next entry of a work tree gets, the
// number its record's ref is to carry. It reserves nothing: the caller runs
// one capture per work tree at a time, from NextTurnSeq to AppendTurn, and
// only after RepairTurns; a caller that breaks either rule can tie an entry
// to a ref another capture wrote.
func (t *TurnsWriter) NextTurnSeq(repoID, root string) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.held(); err != nil {
		return 0, err
	}
	if err := checkRoot(root); err != nil {
		return 0, err
	}
	tl, err := t.w.ReadTimeline(repoID)
	if err != nil {
		return 0, err
	}
	if tr := tl.tree(root); tr != nil {
		return tr.NextSeq, nil
	}
	return 1, nil
}

// AppendTurn adds an entry to a work tree's timeline and makes it durable:
// the last step of a capture, after the record's objects and its ref are in
// the store. The entry's Seq must be NextTurnSeq's number, and its Ref, when
// it has one, must end in that number. The same rules as NextTurnSeq's hold:
// one capture per work tree at a time, and none before RepairTurns.
func (t *TurnsWriter) AppendTurn(repoID, root string, e TurnEntry) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.held(); err != nil {
		return err
	}
	if err := checkRoot(root); err != nil {
		return err
	}
	if err := checkEntry(e); err != nil {
		return err
	}
	tl, err := t.w.ReadTimeline(repoID)
	if err != nil {
		return err
	}
	tr := tl.tree(root)
	if tr == nil {
		tl.Trees = append(tl.Trees, TurnTree{Root: root, NextSeq: 1})
		tr = &tl.Trees[len(tl.Trees)-1]
	}
	if e.Seq != tr.NextSeq {
		return fmt.Errorf("turn %d of %s is out of order: the next is %d", e.Seq, root, tr.NextSeq)
	}
	e.Missing = false
	tr.Turns = append(tr.Turns, e)
	tr.NextSeq++
	return t.w.writeTimeline(repoID, tl)
}

func checkEntry(e TurnEntry) error {
	switch {
	case e.Seq < 1:
		return fmt.Errorf("turn sequence %d is not positive", e.Seq)
	case e.Kind != TurnKindTurn && e.Kind != TurnKindGap:
		return fmt.Errorf("unknown turn kind %q", e.Kind)
	case e.Attribution != TurnOnly && e.Attribution != TurnShared && e.Attribution != TurnUnclear:
		return fmt.Errorf("unknown turn attribution %q", e.Attribution)
	case e.Trigger.Edge != TurnEdgeStart && e.Trigger.Edge != TurnEdgeEnd:
		return fmt.Errorf("unknown turn edge %q", e.Trigger.Edge)
	case (e.Ref == "") != (e.Record == ""):
		return errors.New("a turn needs both its record and its ref, or neither")
	case e.Ref != "" && (!strings.HasPrefix(e.Ref, "refs/turns/") || !strings.HasSuffix(e.Ref, "/"+strconv.Itoa(e.Seq))):
		return fmt.Errorf("ref %q does not name turn %d", e.Ref, e.Seq)
	}
	return nil
}

// PruneTurns applies retention: each work tree keeps its newest
// TurnsKeepPerTree entries that are at most TurnsKeepAge old. The dropped
// entries leave the timeline durably first, then their refs are deleted; the
// caller runs the store's gc afterwards. It returns the refs deleted.
func (t *TurnsWriter) PruneTurns(repoID string, refs TurnRefs) ([]string, error) {
	cutoff := t.w.now().Add(-TurnsKeepAge)
	return t.drop(repoID, refs, func(tr *TurnTree) {
		keep := tr.Turns[:0]
		start := len(tr.Turns) - TurnsKeepPerTree
		for i, e := range tr.Turns {
			if i >= start && !e.At.Before(cutoff) {
				keep = append(keep, e)
			}
		}
		tr.Turns = keep
	})
}

// DropTurnTrees removes whole work trees from the timeline (a worktree or a
// project that was removed), in the same order as PruneTurns.
func (t *TurnsWriter) DropTurnTrees(repoID string, roots []string, refs TurnRefs) ([]string, error) {
	gone := map[string]bool{}
	for _, r := range roots {
		gone[r] = true
	}
	return t.drop(repoID, refs, func(tr *TurnTree) {
		if gone[tr.Root] {
			tr.Turns = nil
			tr.Root = ""
		}
	})
}

func (t *TurnsWriter) drop(repoID string, refs TurnRefs, change func(*TurnTree)) ([]string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.held(); err != nil {
		return nil, err
	}
	tl, err := t.w.ReadTimeline(repoID)
	if err != nil {
		return nil, err
	}
	before, beforeCount, beforeTrees := entryRefs(tl), entryCount(tl), len(tl.Trees)
	trees := tl.Trees[:0]
	for i := range tl.Trees {
		tr := tl.Trees[i]
		tr.Turns = append([]TurnEntry(nil), tr.Turns...)
		change(&tr)
		if tr.Root != "" {
			trees = append(trees, tr)
		}
	}
	tl.Trees = trees
	after := entryRefs(tl)
	var dropped []string
	for ref := range before {
		if !after[ref] {
			dropped = append(dropped, ref)
		}
	}
	if len(dropped) == 0 && entryCount(tl) == beforeCount && len(tl.Trees) == beforeTrees {
		return nil, nil
	}
	sort.Strings(dropped)
	if err := t.w.writeTimeline(repoID, tl); err != nil {
		return nil, err
	}
	if err := turnsAt("prune-written"); err != nil {
		return nil, err
	}
	if len(dropped) == 0 {
		return nil, nil
	}
	if err := refs.DeleteTurnRefs(dropped); err != nil {
		return nil, fmt.Errorf("delete dropped turn refs: %w", err)
	}
	return dropped, nil
}

func entryCount(tl Timeline) int {
	n := 0
	for _, tr := range tl.Trees {
		n += len(tr.Turns)
	}
	return n
}

func entryRefs(tl Timeline) map[string]bool {
	m := map[string]bool{}
	for _, tr := range tl.Trees {
		for _, e := range tr.Turns {
			if e.Ref != "" {
				m[e.Ref] = true
			}
		}
	}
	return m
}

// RepairTurns puts a repository's timeline and turn store back in step, as
// the first thing after taking turns.lock and before the first capture: it
// deletes refs no entry names (a capture or prune cut short), marks entries
// whose record is gone from the store and reports them and any whose ref is
// gone, removes leftover temporary timeline files, and hands each interrupted
// undo's journal to undo (nil reports them as left to finish). It must run
// before the window's first capture: a ref a cut-short capture left behind
// carries the sequence number the next capture would get.
func (t *TurnsWriter) RepairTurns(repoID string, refs TurnRefs, undo TurnUndoRecovery) (TurnRepair, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var rep TurnRepair
	if err := t.held(); err != nil {
		return rep, err
	}
	tl, err := t.w.ReadTimeline(repoID)
	if err != nil {
		return rep, err
	}
	listed, err := refs.ListTurnRefs()
	if err != nil {
		return rep, fmt.Errorf("list turn refs: %w", err)
	}
	named := entryRefs(tl)
	have := map[string]bool{}
	for _, ref := range listed {
		have[ref] = true
		if strings.HasPrefix(ref, "refs/turns/") && !named[ref] {
			rep.DeletedRefs = append(rep.DeletedRefs, ref)
		}
	}
	sort.Strings(rep.DeletedRefs)
	if len(rep.DeletedRefs) > 0 {
		if err := refs.DeleteTurnRefs(rep.DeletedRefs); err != nil {
			return rep, fmt.Errorf("delete leftover turn refs: %w", err)
		}
	}
	changed := false
	for i := range tl.Trees {
		tr := &tl.Trees[i]
		for j := range tr.Turns {
			e := &tr.Turns[j]
			if e.Record == "" {
				continue
			}
			ok, err := refs.HasRecord(e.Record)
			if err != nil {
				return rep, fmt.Errorf("check turn record %s: %w", e.Record, err)
			}
			if e.Missing != !ok {
				e.Missing = !ok
				changed = true
			}
			if !ok || !have[e.Ref] {
				rep.Missing = append(rep.Missing, TurnMissing{Root: tr.Root, Seq: e.Seq, Record: e.Record, RecordGone: !ok, RefGone: !have[e.Ref]})
			}
		}
	}
	if changed {
		if err := t.w.writeTimeline(repoID, tl); err != nil {
			return rep, err
		}
	}
	dir := filepath.Join(t.w.TurnsDir(), repoID)
	temps, _ := filepath.Glob(filepath.Join(dir, timelineTemp))
	for _, p := range temps {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return rep, err
		}
	}
	journals, _ := filepath.Glob(filepath.Join(dir, "undo-*.json"))
	sort.Strings(journals)
	for _, j := range journals {
		if undo == nil {
			rep.Undos = append(rep.Undos, "an undo was interrupted and is left to finish: "+filepath.Base(j))
			continue
		}
		line, err := undo(j)
		if err != nil {
			line = fmt.Sprintf("an interrupted undo could not be finished (%s): %v", filepath.Base(j), err)
		}
		rep.Undos = append(rep.Undos, line)
	}
	return rep, nil
}

// ClearStaleTempIndexes removes the temporary indexes (<home>/tmp/index-*)
// that are older than staleTempIndexAge, left by a capture, diff or snapshot
// that was cut short. It returns the names removed.
func (t *TurnsWriter) ClearStaleTempIndexes() ([]string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.held(); err != nil {
		return nil, err
	}
	dir := filepath.Join(t.w.home, "tmp")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	cutoff := t.w.now().Add(-staleTempIndexAge)
	var removed []string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "index-") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return removed, err
		}
		removed = append(removed, e.Name())
	}
	return removed, nil
}

// writeTimeline writes timeline.json through a temporary file in its folder,
// syncs the file, renames it into place and syncs the folder, so once it
// returns the new timeline survives a crash.
func (w *Workspace) writeTimeline(repoID string, tl Timeline) error {
	tl.Version = timelineVersion
	var out any = tl
	if leftOutCount(tl) > turnsShareLeftOut {
		out = shareLeftOut(tl)
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the turn timeline: %w", err)
	}
	path := w.TimelinePath(repoID)
	dir := filepath.Dir(path)
	var made []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(d); !errors.Is(err, os.ErrNotExist) || filepath.Dir(d) == d {
			break
		}
		made = append(made, d)
	}
	if len(made) > 0 {
		if err := os.MkdirAll(dir, dirMode); err != nil {
			return fmt.Errorf("create folder %s: %w", dir, err)
		}
		for i := len(made) - 1; i >= 0; i-- {
			if err := syncDir(filepath.Dir(made[i])); err != nil {
				return err
			}
		}
	}
	tmp, err := os.CreateTemp(dir, timelineTemp)
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	fail := func(err error) error {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Chmod(fileMode); err != nil {
		return fail(fmt.Errorf("set permissions on %s: %w", path, err))
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(fmt.Errorf("write %s: %w", path, err))
	}
	if err := tmp.Sync(); err != nil {
		return fail(fmt.Errorf("sync %s: %w", path, err))
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("close %s: %w", path, err)
	}
	if err := turnsAt("timeline-temp"); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("replace %s: %w", path, err)
	}
	if err := turnsAt("timeline-renamed"); err != nil {
		return err
	}
	return syncDir(dir)
}

var syncDir = func(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open folder %s: %w", dir, err)
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return fmt.Errorf("sync folder %s: %w", dir, err)
	}
	return nil
}
