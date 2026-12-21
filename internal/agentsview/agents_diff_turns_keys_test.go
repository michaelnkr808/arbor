package agentsview

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func realViewEnv(t *testing.T) (realTurnView, string, string) {
	t.Helper()
	home := t.TempDir()
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	g, err := gitwork.New(home)
	if err != nil {
		t.Fatal(err)
	}
	return realTurnView{ws: workspace.Open(home), g: g}, home, repo
}

func TestReadingATurnNeverCreatesTheStore(t *testing.T) {
	o, home, repo := realViewEnv(t)
	_, _, _, err := o.Turn(context.Background(), "r1", repo, strings.Repeat("2", 40))
	if !errors.Is(err, gitwork.ErrTurnSnapshotMissing) {
		t.Fatalf("a read with no store: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "turns", "r1.git")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the read created the store: %v", err)
	}
}

func TestATurnRecordMissingFromARealStoreIsTheTypedError(t *testing.T) {
	o, _, repo := realViewEnv(t)
	if _, err := o.g.OpenTurnStore(context.Background(), "r1", repo); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := o.Turn(context.Background(), "r1", repo, strings.Repeat("2", 40))
	if !errors.Is(err, gitwork.ErrTurnSnapshotMissing) {
		t.Fatalf("a read of a record the store lacks: %v", err)
	}
	g := &viewGit{diffOps: nil, tl: viewTimeline("A1"), errs: map[string]error{}}
	g.errs["r5"] = err
	msg := readTurn(context.Background(), g, turnQuery{dir: viewRoot, name: "A1", key: "claude:A1", root: viewRoot})
	if msg.Turn == nil || !strings.Contains(msg.Turn.Why, "gone from Arbor's store") {
		t.Errorf("the pane for a real missing record: %+v", msg)
	}
}

type flakyView struct {
	*viewGit
	mu    sync.Mutex
	calls int
}

func (f *flakyView) Turn(ctx context.Context, a, b, record string) ([]gitwork.FileStat, bool, *gitwork.DiffResult, error) {
	f.mu.Lock()
	f.calls++
	n := f.calls
	f.mu.Unlock()
	if n == 1 {
		return nil, false, nil, gitwork.ErrTurnSnapshotMissing
	}
	return f.viewGit.Turn(ctx, a, b, record)
}

func TestARefThatVanishesMidReadIsReadOnceMore(t *testing.T) {
	f := &flakyView{viewGit: &viewGit{tl: viewTimeline("A1"), errs: map[string]error{}}}
	msg := readTurn(context.Background(), f, turnQuery{dir: viewRoot, name: "A1", key: "claude:A1", root: viewRoot})
	if f.calls != 2 || msg.Turn == nil || msg.Turn.Why != "" || msg.Result == nil {
		t.Errorf("calls %d, msg %+v", f.calls, msg)
	}
}

func TestAReadHoldsTheReposLockWhileItReads(t *testing.T) {
	var held, released int
	g := &viewGit{tl: viewTimeline("A1"), errs: map[string]error{}}
	q := turnQuery{dir: viewRoot, name: "A1", key: "claude:A1", root: viewRoot, lock: func(id string) func() {
		held++
		return func() { released++ }
	}}
	readTurn(context.Background(), g, q)
	if held != 1 || released != 1 {
		t.Errorf("lock taken %d times, released %d", held, released)
	}
}

func TestATurnWithNoNetChangeSaysSo(t *testing.T) {
	g := &viewGit{tl: viewTimeline("A1"), errs: map[string]error{}}
	e := &emptyTurn{viewGit: g}
	msg := readTurn(context.Background(), e, turnQuery{dir: viewRoot, name: "A1", key: "claude:A1", root: viewRoot})
	if msg.Turn == nil || !strings.Contains(msg.Turn.Why, "Nothing in the folder changed during this turn") || !strings.Contains(msg.Turn.Strip, "turn 4 of 4") {
		t.Errorf("a turn with no net change: %+v", msg.Turn)
	}
}

type emptyTurn struct{ *viewGit }

func (e *emptyTurn) Turn(context.Context, string, string, string) ([]gitwork.FileStat, bool, *gitwork.DiffResult, error) {
	return nil, false, &gitwork.DiffResult{}, nil
}

func keyedTimeline() workspace.Timeline {
	return workspace.Timeline{Version: 1, Trees: []workspace.TurnTree{{Root: viewRoot, NextSeq: 4, Turns: []workspace.TurnEntry{
		{Seq: 1, At: viewDay, Kind: workspace.TurnKindTurn, Record: "r1", Working: []string{"old name"}, WorkingKeys: []string{"claude:A1"}, Attribution: workspace.TurnOnly},
		{Seq: 2, At: viewDay.Add(time.Minute), Kind: workspace.TurnKindTurn, Record: "r2", Working: []string{"twin"}, WorkingKeys: []string{"claude:B1"}, Attribution: workspace.TurnOnly},
		{Seq: 3, At: viewDay.Add(2 * time.Minute), Kind: workspace.TurnKindTurn, Record: "r3", Working: []string{"twin"}, WorkingKeys: []string{"claude:A1"}, Attribution: workspace.TurnOnly},
	}}}}
}

func TestARenamedAgentKeepsItsEarlierTurns(t *testing.T) {
	g := &viewGit{tl: keyedTimeline(), errs: map[string]error{}}
	msg := readTurn(context.Background(), g, turnQuery{dir: viewRoot, name: "twin", key: "claude:A1", root: viewRoot})
	if msg.Turn == nil || len(msg.Turn.Seqs) != 2 || msg.Turn.Seqs[0] != 1 || msg.Turn.Seqs[1] != 3 {
		t.Errorf("entries of the renamed agent: %+v", msg.Turn)
	}
}

func TestTwoAgentsWithTheSameNameDoNotSeeEachOthersTurns(t *testing.T) {
	g := &viewGit{tl: keyedTimeline(), errs: map[string]error{}}
	msg := readTurn(context.Background(), g, turnQuery{dir: viewRoot, name: "twin", key: "claude:B1", root: viewRoot})
	if msg.Turn == nil || len(msg.Turn.Seqs) != 1 || msg.Turn.Seqs[0] != 2 {
		t.Errorf("entries of the other twin: %+v", msg.Turn)
	}
}

func TestBracketAfterZIsTheFoldChordsSecondKeyNotATurnStep(t *testing.T) {
	r, _ := turnViewRig(t, true)
	r.toTurns(t)
	cur := r.s.agents.Diff.Turn.Cur
	r.press(t, "z")
	if !r.s.FoldPrefixPending() {
		t.Fatal("z did not start the chord")
	}
	r.press(t, "[")
	if r.s.agents.Diff.Turn.Cur != cur {
		t.Errorf("[ after z stepped the turn: %d -> %d", cur, r.s.agents.Diff.Turn.Cur)
	}
	if r.s.FoldPrefixPending() {
		t.Error("[ after z left the chord pending")
	}
}

func TestTurnEntriesRecordTheAgentsRowKeysAlongsideNames(t *testing.T) {
	r := newTurnRig(t, map[string]string{"/w/repo": "/w/repo"})
	r.start("claude:a", "fa", "/w/repo")
	r.start("claude:b", "fb", "/w/repo")
	r.end("claude:a", "fa", "/w/repo")
	for _, e := range r.entries(t, "/w/repo") {
		if e.Kind == workspace.TurnKindTurn && (len(e.WorkingKeys) != len(e.Working) || len(e.WorkingKeys) == 0) {
			t.Errorf("entry %d: names %v, keys %v", e.Seq, e.Working, e.WorkingKeys)
		}
		if e.Kind == workspace.TurnKindTurn && e.WorkingKeys[0] != "claude:a" {
			t.Errorf("entry %d keys %v", e.Seq, e.WorkingKeys)
		}
	}
}

func TestAGapFromBeforeTheAgentFirstAppearedIsNotInItsSteps(t *testing.T) {
	tl := keyedTimeline()
	gap := workspace.TurnEntry{Seq: 9, At: viewDay.Add(-time.Hour), Kind: workspace.TurnKindGap, Record: "rg", Attribution: workspace.TurnUnclear}
	tl.Trees[0].Turns = append([]workspace.TurnEntry{gap}, tl.Trees[0].Turns...)
	g := &viewGit{tl: tl, errs: map[string]error{}}
	msg := readTurn(context.Background(), g, turnQuery{dir: viewRoot, name: "x", key: "claude:A1", root: viewRoot})
	if msg.Turn == nil || len(msg.Turn.Seqs) != 2 || msg.Turn.Seqs[0] != 1 {
		t.Errorf("entries: %+v", msg.Turn)
	}
}

func TestAnOpenTurnsViewCountsANewTurnWhenItLands(t *testing.T) {
	r, g := turnViewRig(t, true)
	r.toTurns(t)
	if !strings.Contains(r.turnsPane(), "turn 4 of 4") {
		t.Fatalf("start:\n%s", r.turnsPane())
	}
	if cmd := r.s.refreshTurnView(); cmd != nil {
		if msg := cmd(); msg != nil {
			t.Fatalf("a refresh with nothing new answered: %+v", msg)
		}
	}
	name := g.tl.Trees[0].Turns[0].Working[0]
	last := g.tl.Trees[0].Turns[4]
	g.tl.Trees[0].Turns = append(g.tl.Trees[0].Turns, workspace.TurnEntry{Seq: 6, At: last.At.Add(time.Minute), Kind: workspace.TurnKindTurn, Record: "r6", Working: []string{name}, Attribution: workspace.TurnOnly})
	cmd := r.s.refreshTurnView()
	if cmd == nil {
		t.Fatal("no refresh of an open turns view")
	}
	r.s.Update(cmd())
	pane := r.turnsPane()
	if !strings.Contains(pane, "turn 4 of 5") {
		t.Errorf("the count did not grow while the same turn stayed:\n%s", pane)
	}
}
