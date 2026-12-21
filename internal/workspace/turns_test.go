package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

var errTurnCrash = errors.New("crash")

type fakeTurnStore struct {
	objects     map[string]bool
	refs        map[string]string
	deleteCrash int
}

func newFakeTurnStore() *fakeTurnStore {
	return &fakeTurnStore{objects: map[string]bool{}, refs: map[string]string{}, deleteCrash: -1}
}

func (f *fakeTurnStore) ListTurnRefs() ([]string, error) {
	var out []string
	for r := range f.refs {
		out = append(out, r)
	}
	sort.Strings(out)
	return out, nil
}

func (f *fakeTurnStore) DeleteTurnRefs(refs []string) error {
	for i, r := range refs {
		if f.deleteCrash >= 0 && i >= f.deleteCrash {
			return errTurnCrash
		}
		delete(f.refs, r)
	}
	return nil
}

func (f *fakeTurnStore) HasRecord(commit string) (bool, error) { return f.objects[commit], nil }

const turnRepo = "repo-1"

var turnNow = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func turnHome(t *testing.T) (string, *TurnsWriter) {
	t.Helper()
	home := t.TempDir()
	return home, openTurnWriter(t, home)
}

func openTurnWriter(t *testing.T, home string) *TurnsWriter {
	t.Helper()
	w := Open(home)
	w.SetClock(func() time.Time { return turnNow })
	tw, ok, err := w.HoldTurnsLock()
	if err != nil || !ok {
		t.Fatalf("HoldTurnsLock: ok %v, err %v", ok, err)
	}
	t.Cleanup(tw.Release)
	return tw
}

func treeKey(root string) string { return strings.ReplaceAll(strings.Trim(root, "/"), "/", "-") }

func captureTurn(t *testing.T, tw *TurnsWriter, st *fakeTurnStore, root string, at time.Time, steps int) error {
	t.Helper()
	seq, err := tw.NextTurnSeq(turnRepo, root)
	if err != nil {
		t.Fatal(err)
	}
	rec := fmt.Sprintf("rec-%s-%d", treeKey(root), seq)
	ref := fmt.Sprintf("refs/turns/%s/%d", treeKey(root), seq)
	if steps < 1 {
		return errTurnCrash
	}
	st.objects[rec] = true
	if steps < 2 {
		return errTurnCrash
	}
	st.refs[ref] = rec
	if steps < 3 {
		return errTurnCrash
	}
	return tw.AppendTurn(turnRepo, root, TurnEntry{
		Seq: seq, At: at, Kind: TurnKindTurn, BaseTree: "tree-" + rec, Record: rec, Ref: ref,
		Trigger: TurnTrigger{Agent: "fa", Edge: TurnEdgeEnd}, Working: []string{"fa"}, Attribution: TurnOnly,
	})
}

func crashAt(t *testing.T, step string) {
	t.Helper()
	turnsStep = func(s string) error {
		if s == step {
			return errTurnCrash
		}
		return nil
	}
	t.Cleanup(func() { turnsStep = nil })
}

func checkTurnsConsistent(t *testing.T, home string, st *fakeTurnStore) Timeline {
	t.Helper()
	tl, err := Open(home).ReadTimeline(turnRepo)
	if err != nil {
		t.Fatalf("timeline unreadable: %v", err)
	}
	named := map[string]bool{}
	for _, tr := range tl.Trees {
		last := 0
		for _, e := range tr.Turns {
			if e.Seq <= last || e.Seq >= tr.NextSeq {
				t.Errorf("%s: turn %d out of order (last %d, next %d)", tr.Root, e.Seq, last, tr.NextSeq)
			}
			last = e.Seq
			if e.Ref == "" {
				continue
			}
			named[e.Ref] = true
			if st.refs[e.Ref] != e.Record {
				t.Errorf("%s turn %d: ref %s points at %q, want %q", tr.Root, e.Seq, e.Ref, st.refs[e.Ref], e.Record)
			}
			if !st.objects[e.Record] && !e.Missing {
				t.Errorf("%s turn %d: record gone but not marked missing", tr.Root, e.Seq)
			}
		}
	}
	for ref := range st.refs {
		if !named[ref] {
			t.Errorf("ref %s is named by no timeline entry", ref)
		}
	}
	if temps, _ := filepath.Glob(filepath.Join(home, "turns", turnRepo, "timeline-*.tmp")); len(temps) > 0 {
		t.Errorf("temporary timeline files left: %v", temps)
	}
	return tl
}

func turnSeqs(tl Timeline, root string) []int {
	var out []int
	if tr := tl.tree(root); tr != nil {
		for _, e := range tr.Turns {
			out = append(out, e.Seq)
		}
	}
	return out
}

func TestTurnCaptureCrashAtEachStepIsRepaired(t *testing.T) {
	root := "/work/a"
	for _, c := range []struct {
		name  string
		steps int
		hook  string
		kept  []int
	}{
		{"before objects", 0, "", []int{1}},
		{"after objects", 1, "", []int{1}},
		{"after update-ref", 2, "", []int{1}},
		{"timeline temp written", 3, "timeline-temp", []int{1}},
		{"timeline renamed, folder not synced", 3, "timeline-renamed", []int{1, 2}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, tw := turnHome(t)
			st := newFakeTurnStore()
			if err := captureTurn(t, tw, st, root, turnNow, 3); err != nil {
				t.Fatal(err)
			}
			if c.hook != "" {
				crashAt(t, c.hook)
			}
			if err := captureTurn(t, tw, st, root, turnNow, c.steps); !errors.Is(err, errTurnCrash) {
				t.Fatalf("capture: got %v, want the injected crash", err)
			}
			turnsStep = nil
			tw.Release()

			tw = openTurnWriter(t, home)
			rep, err := tw.RepairTurns(turnRepo, st, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(rep.Missing) != 0 {
				t.Errorf("missing after repair: %+v", rep.Missing)
			}
			tl := checkTurnsConsistent(t, home, st)
			if got := turnSeqs(tl, root); !reflect.DeepEqual(got, c.kept) {
				t.Errorf("turns after repair %v, want %v", got, c.kept)
			}
			if err := captureTurn(t, tw, st, root, turnNow, 3); err != nil {
				t.Fatalf("capture after repair: %v", err)
			}
			tl = checkTurnsConsistent(t, home, st)
			if got, want := turnSeqs(tl, root), append(append([]int(nil), c.kept...), c.kept[len(c.kept)-1]+1); !reflect.DeepEqual(got, want) {
				t.Errorf("turns after the next capture %v, want %v", got, want)
			}
		})
	}
}

func TestTurnPruneCrashAtEachStepIsRepaired(t *testing.T) {
	root := "/work/a"
	for _, c := range []struct {
		name        string
		hook        string
		deleteCrash int
	}{
		{"timeline temp written", "timeline-temp", -1},
		{"timeline renamed, folder not synced", "timeline-renamed", -1},
		{"timeline durable, refs not deleted", "prune-written", -1},
		{"refs half deleted", "", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, tw := turnHome(t)
			st := newFakeTurnStore()
			for _, age := range []time.Duration{40, 35, 31, 2, 1} {
				if err := captureTurn(t, tw, st, root, turnNow.Add(-age*24*time.Hour), 3); err != nil {
					t.Fatal(err)
				}
			}
			if c.hook != "" {
				crashAt(t, c.hook)
			}
			st.deleteCrash = c.deleteCrash
			if _, err := tw.PruneTurns(turnRepo, st); !errors.Is(err, errTurnCrash) {
				t.Fatalf("prune: got %v, want the injected crash", err)
			}
			turnsStep = nil
			st.deleteCrash = -1
			tw.Release()

			tw = openTurnWriter(t, home)
			if _, err := tw.RepairTurns(turnRepo, st, nil); err != nil {
				t.Fatal(err)
			}
			checkTurnsConsistent(t, home, st)
			if _, err := tw.PruneTurns(turnRepo, st); err != nil {
				t.Fatal(err)
			}
			tl := checkTurnsConsistent(t, home, st)
			if got := turnSeqs(tl, root); !reflect.DeepEqual(got, []int{4, 5}) {
				t.Errorf("turns after the prune %v, want [4 5]", got)
			}
			if len(st.refs) != 2 {
				t.Errorf("refs left %d, want 2", len(st.refs))
			}
		})
	}
}

func TestTurnRetentionKeepsNewestHundredWithinThirtyDays(t *testing.T) {
	home, tw := turnHome(t)
	st := newFakeTurnStore()
	a, b := "/work/a", "/work/b"
	for i := 0; i < 105; i++ {
		if err := captureTurn(t, tw, st, a, turnNow.Add(-time.Duration(105-i)*time.Minute), 3); err != nil {
			t.Fatal(err)
		}
	}
	for _, age := range []time.Duration{31 * 24 * time.Hour, 29 * 24 * time.Hour, time.Hour} {
		if err := captureTurn(t, tw, st, b, turnNow.Add(-age), 3); err != nil {
			t.Fatal(err)
		}
	}
	dropped, err := tw.PruneTurns(turnRepo, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(dropped) != 6 {
		t.Errorf("dropped %d refs, want 6: %v", len(dropped), dropped)
	}
	tl := checkTurnsConsistent(t, home, st)
	gotA := turnSeqs(tl, a)
	if len(gotA) != TurnsKeepPerTree || gotA[0] != 6 || gotA[len(gotA)-1] != 105 {
		t.Errorf("work tree a keeps %d turns from %v, want 100 from 6 to 105", len(gotA), gotA[:1])
	}
	if got := turnSeqs(tl, b); !reflect.DeepEqual(got, []int{2, 3}) {
		t.Errorf("work tree b keeps %v, want [2 3]", got)
	}
	if next, _ := tw.NextTurnSeq(turnRepo, a); next != 106 {
		t.Errorf("next sequence after the prune %d, want 106", next)
	}

	dropped, err = tw.DropTurnTrees(turnRepo, []string{a}, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(dropped) != 100 {
		t.Errorf("dropping work tree a deleted %d refs, want 100", len(dropped))
	}
	tl = checkTurnsConsistent(t, home, st)
	if tl.tree(a) != nil || tl.tree(b) == nil {
		t.Errorf("after dropping a: trees %+v", tl.Trees)
	}
	if len(st.refs) != 2 {
		t.Errorf("refs left %d, want 2", len(st.refs))
	}
}

func TestTurnGapEntriesWithoutRecordsArePruned(t *testing.T) {
	home, tw := turnHome(t)
	st := newFakeTurnStore()
	root := "/work/a"
	gap := TurnEntry{Seq: 1, At: turnNow.Add(-40 * 24 * time.Hour), Kind: TurnKindGap, BaseTree: "t1",
		Trigger: TurnTrigger{Agent: "fa", Edge: TurnEdgeStart}, Attribution: TurnUnclear}
	if err := tw.AppendTurn(turnRepo, root, gap); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.PruneTurns(turnRepo, st); err != nil {
		t.Fatal(err)
	}
	tl := checkTurnsConsistent(t, home, st)
	if got := turnSeqs(tl, root); len(got) != 0 {
		t.Errorf("old gap entry kept: %v", got)
	}
}

func TestTurnsLockRefusesASecondWriter(t *testing.T) {
	home := t.TempDir()
	a, b := Open(home), Open(home)
	ta, ok, err := a.HoldTurnsLock()
	if err != nil || !ok {
		t.Fatalf("first writer: ok %v, err %v", ok, err)
	}
	if tb, ok, err := b.HoldTurnsLock(); err != nil || ok || tb != nil {
		t.Fatalf("second writer got the lock: ok %v, err %v", ok, err)
	}
	ta.Release()
	if _, err := ta.NextTurnSeq(turnRepo, "/work/a"); !errors.Is(err, errTurnsNotHeld) {
		t.Errorf("a released writer still writes: %v", err)
	}
	tb, ok, err := b.HoldTurnsLock()
	if err != nil || !ok {
		t.Fatalf("second writer after release: ok %v, err %v", ok, err)
	}
	tb.Release()
}

func TestTurnRepairReportsMissingRecordsAndRefs(t *testing.T) {
	home, tw := turnHome(t)
	st := newFakeTurnStore()
	root := "/work/a"
	for i := 0; i < 3; i++ {
		if err := captureTurn(t, tw, st, root, turnNow, 3); err != nil {
			t.Fatal(err)
		}
	}
	delete(st.objects, "rec-work-a-1")
	delete(st.refs, "refs/turns/work-a/2")
	rep, err := tw.RepairTurns(turnRepo, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []TurnMissing{
		{Root: root, Seq: 1, Record: "rec-work-a-1", RecordGone: true},
		{Root: root, Seq: 2, Record: "rec-work-a-2", RefGone: true},
	}
	if !reflect.DeepEqual(rep.Missing, want) {
		t.Errorf("missing %+v, want %+v", rep.Missing, want)
	}
	tl, _ := Open(home).ReadTimeline(turnRepo)
	if e := tl.tree(root).Turns; !e[0].Missing || e[1].Missing || e[2].Missing {
		t.Errorf("missing marks %v %v %v, want only turn 1", e[0].Missing, e[1].Missing, e[2].Missing)
	}
	st.objects["rec-work-a-1"] = true
	if _, err := tw.RepairTurns(turnRepo, st, nil); err != nil {
		t.Fatal(err)
	}
	tl, _ = Open(home).ReadTimeline(turnRepo)
	if tl.tree(root).Turns[0].Missing {
		t.Error("a record that is back is still marked missing")
	}
}

func TestTurnRepairLeavesRefsAloneWhenTheTimelineIsDamaged(t *testing.T) {
	home, tw := turnHome(t)
	st := newFakeTurnStore()
	if err := captureTurn(t, tw, st, "/work/a", turnNow, 3); err != nil {
		t.Fatal(err)
	}
	path := Open(home).TimelinePath(turnRepo)
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.RepairTurns(turnRepo, st, nil); err == nil {
		t.Fatal("repair of a damaged timeline did not fail")
	}
	if len(st.refs) != 1 {
		t.Errorf("refs deleted from a damaged timeline: %d left", len(st.refs))
	}
	if data, _ := os.ReadFile(path); string(data) != "{not json" {
		t.Error("the damaged timeline was written over")
	}
}

func TestTurnRepairHandsInterruptedUndosToTheHook(t *testing.T) {
	home, tw := turnHome(t)
	st := newFakeTurnStore()
	dir := filepath.Join(home, "turns", turnRepo)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(dir, "undo-7.json")
	if err := os.WriteFile(journal, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := tw.RepairTurns(turnRepo, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Undos) != 1 || !strings.Contains(rep.Undos[0], "undo-7.json") {
		t.Errorf("without a hook: %v", rep.Undos)
	}
	var got []string
	rep, err = tw.RepairTurns(turnRepo, st, func(j string) (string, error) {
		got = append(got, j)
		return "finished", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{journal}) || !reflect.DeepEqual(rep.Undos, []string{"finished"}) {
		t.Errorf("hook got %v, report %v", got, rep.Undos)
	}
}

func TestTurnRepairClearsOnlyStaleTempIndexes(t *testing.T) {
	home, tw := turnHome(t)
	tmp := filepath.Join(home, "tmp")
	old := turnNow.Add(-2 * time.Hour)
	for _, name := range []string{"index-old", "index-new"} {
		if err := os.MkdirAll(filepath.Join(tmp, name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tmp, name, "index"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tmp, "summary-1.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index-old", "summary-1.txt"} {
		if err := os.Chtimes(filepath.Join(tmp, name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(filepath.Join(tmp, "index-new"), turnNow, turnNow); err != nil {
		t.Fatal(err)
	}
	removed, err := tw.ClearStaleTempIndexes()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(removed, []string{"index-old"}) {
		t.Errorf("removed %v, want [index-old]", removed)
	}
	for _, name := range []string{"index-new", "summary-1.txt"} {
		if _, err := os.Stat(filepath.Join(tmp, name)); err != nil {
			t.Errorf("%s was removed: %v", name, err)
		}
	}
}

func TestTurnAppendRefusesOutOfOrderAndBadEntries(t *testing.T) {
	_, tw := turnHome(t)
	ok := TurnEntry{Seq: 1, At: turnNow, Kind: TurnKindTurn, BaseTree: "t", Record: "r", Ref: "refs/turns/k/1",
		Trigger: TurnTrigger{Agent: "fa", Edge: TurnEdgeEnd}, Attribution: TurnOnly}
	for name, change := range map[string]func(*TurnEntry){
		"skipped sequence": func(e *TurnEntry) { e.Seq, e.Ref = 2, "refs/turns/k/2" },
		"ref of another":   func(e *TurnEntry) { e.Ref = "refs/turns/k/3" },
		"ref elsewhere":    func(e *TurnEntry) { e.Ref = "refs/heads/1" },
		"record no ref":    func(e *TurnEntry) { e.Ref = "" },
		"attribution":      func(e *TurnEntry) { e.Attribution = "mine" },
		"kind":             func(e *TurnEntry) { e.Kind = "undo" },
		"edge":             func(e *TurnEntry) { e.Trigger.Edge = "middle" },
	} {
		e := ok
		change(&e)
		if err := tw.AppendTurn(turnRepo, "/work/a", e); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := tw.AppendTurn(turnRepo, "work/a", ok); err == nil {
		t.Error("relative root accepted")
	}
	if err := tw.AppendTurn("../x", "/work/a", ok); err == nil {
		t.Error("repo id with a path accepted")
	}
	if err := tw.AppendTurn(turnRepo, "/work/a", ok); err != nil {
		t.Fatal(err)
	}
}

func TestTurnTimelineFileIsPrivate(t *testing.T) {
	home, tw := turnHome(t)
	if err := captureTurn(t, tw, newFakeTurnStore(), "/work/a", turnNow, 3); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(Open(home).TimelinePath(turnRepo))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("timeline mode %04o, want 0600", fi.Mode().Perm())
	}
	ids, err := Open(home).TurnRepoIDs()
	if err != nil || !reflect.DeepEqual(ids, []string{turnRepo}) {
		t.Errorf("repo ids %v, %v", ids, err)
	}
}

func TestTurnFirstTimelineWriteSyncsTheFoldersItMade(t *testing.T) {
	home := filepath.Join(t.TempDir(), "arbor")
	tw := openTurnWriter(t, home)
	var synced []string
	real := syncDir
	syncDir = func(dir string) error {
		synced = append(synced, dir)
		return real(dir)
	}
	t.Cleanup(func() { syncDir = real })
	if err := captureTurn(t, tw, newFakeTurnStore(), "/work/a", turnNow, 3); err != nil {
		t.Fatal(err)
	}
	turns := filepath.Join(home, "turns")
	want := []string{home, turns, filepath.Join(turns, turnRepo)}
	if !reflect.DeepEqual(synced, want) {
		t.Errorf("first write synced %v, want %v", synced, want)
	}
	synced = nil
	if err := captureTurn(t, tw, newFakeTurnStore(), "/work/a", turnNow, 3); err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(turns, turnRepo)}; !reflect.DeepEqual(synced, want) {
		t.Errorf("second write synced %v, want %v", synced, want)
	}
}
