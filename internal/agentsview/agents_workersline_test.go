package agentsview

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests cover the one-line fold of a lead's live workers:
// "3 workers · 1 needs you", Enter opening it, a worker that needs you still
// reaching Needs you and W, and the leftover worktrees staying out of the
// default list.

func threeWorkersAndADoneOne() []crew.Worker {
	return []crew.Worker{
		worker("w1", "write docs", false, crew.Report{}),
		worker("w2", "fix bug", false, crew.Report{}),
		worker("w3", "pick color", true, blockedReport("r3", "which color?")),
		worker("w4", "old job", true, doneReport),
	}
}

func TestTheWorkersLineSaysHowManyAreLiveAndHowManyNeedYou(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle, threeWorkersAndADoneOne()...)
	line := findRow(t, s, "workers:claude:L1")
	if line.Name != MarkFolded+" 3 workers · 1 needs you" {
		t.Errorf("line = %q", line.Name)
	}
	// Closed by default: no worker row and no finished row is drawn.
	for _, key := range []string{"worker:L1:w1", "worker:L1:w3", "worker:L1:w4", "finished:claude:L1"} {
		if hasRow(s, key) {
			t.Errorf("%s is drawn while the line is closed", key)
		}
	}
	// Without a blocked worker the line has no "needs you" part.
	s.agents.Crews["L1"] = crew.Lead{Workers: []crew.Worker{worker("w1", "a", false, crew.Report{})}}
	if got := findRow(t, s, "workers:claude:L1").Name; got != MarkFolded+" 1 worker" {
		t.Errorf("line = %q", got)
	}
	// Only finished workers: nothing is live.
	s.agents.Crews["L1"] = crew.Lead{Workers: []crew.Worker{worker("w4", "old", true, doneReport)}}
	if got := findRow(t, s, "workers:claude:L1").Name; got != MarkFolded+" 1 worker · all finished" {
		t.Errorf("line = %q", got)
	}
}

func TestEnterOnTheWorkersLineOpensAndClosesIt(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle, threeWorkersAndADoneOne()...)
	s.agents.CursorKey = "workers:claude:L1"
	if cmd, used := s.handleAgentsKey(keyEnter()); cmd != nil || !used {
		t.Fatalf("enter on the line: cmd %v used %v", cmd, used)
	}
	if line := findRow(t, s, "workers:claude:L1"); line.Name != MarkOpen+" 3 workers · 1 needs you" {
		t.Errorf("line = %q after opening", line.Name)
	}
	for _, key := range []string{"worker:L1:w1", "worker:L1:w2", "worker:L1:w3", "finished:claude:L1"} {
		if !hasRow(s, key) {
			t.Errorf("%s is missing while the line is open: %q", key, rowNames(s))
		}
	}
	if row, ok := s.CursorRow(); !ok || row.Key != "workers:claude:L1" {
		t.Errorf("the cursor left the line: %+v", row)
	}
	s.handleAgentsKey(keyEnter())
	if hasRow(s, "worker:L1:w1") {
		t.Error("the second enter should close the line")
	}
}

func TestLeftoverWorktreesAreHiddenByDefaultAndListedByTheCommand(t *testing.T) {
	s, h, alpha, _ := newState(t)
	dir := filepath.Join(alpha.Path, ".claude", "worktrees", "agent-old")
	s.agents.Worktrees = map[string][]WorkerWorktree{alpha.ID: {{Dir: dir, Branch: "worktree-agent-old", Changed: 4, Known: true}}}
	place(s, map[string]workspace.Project{"L1": alpha}, session("L1", claudecode.StateIdle))
	if hasRow(s, "worktree:"+dir) {
		t.Fatal("a leftover worktree is in the default list")
	}
	s.SetWorktreeReader(fakeStatter{files: 7})
	cmd := s.ToggleWorktrees()
	if !hasRow(s, "worktree:"+dir) {
		t.Fatalf("the command did not list it: %q", rowNames(s))
	}
	if cmd == nil {
		t.Fatal("no read command")
	}
	if _, ok := s.Update(cmd()); !ok {
		t.Fatal("the read result was not taken")
	}
	row := findRow(t, s, "worktree:"+dir)
	if row.Name != "worker worktree: worktree-agent-old" || row.State != "7 changed files" {
		t.Errorf("row = %q | %q", row.Name, row.State)
	}
	if !strings.Contains(h.notice, "1 worker worktree listed") {
		t.Errorf("notice = %q", h.notice)
	}
	s.ToggleWorktrees()
	if hasRow(s, "worktree:"+dir) {
		t.Error("the second command should hide them")
	}
}

// fakeStatter answers :worktrees' read with a fixed number of changed files.
type fakeStatter struct{ files int }

func (f fakeStatter) DiffStatRepo(context.Context, string) ([]gitwork.FileStat, bool, error) {
	return make([]gitwork.FileStat, f.files), false, nil
}

func TestAWorkerThatNeedsYouIsStillInNeedsYouAndInNextUp(t *testing.T) {
	s, h, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle, threeWorkersAndADoneOne()...)
	if s.NeedYou() != 1 {
		t.Errorf("NeedYou = %d, want 1: the folded worker must still count", s.NeedYou())
	}
	s.NextUp() // W
	if row, ok := s.CursorRow(); !ok || row.Key != "claude:L1" {
		t.Errorf("W landed on %+v (notice %q), want the lead", row, h.notice)
	}
	// the line and the worker rows are never jump targets
	for _, r := range s.nextUpRows() {
		if r.WorkersGroup || r.Worker {
			t.Errorf("next up lists %q", r.Key)
		}
	}
}
