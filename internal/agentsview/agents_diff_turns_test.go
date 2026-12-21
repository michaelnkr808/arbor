package agentsview

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const viewRoot = "/work/repo"

type viewGit struct {
	diffOps
	tl    workspace.Timeline
	errs  map[string]error
	turns []string
}

func (g *viewGit) RepoRoot(_ context.Context, dir string) (string, error) {
	g.turns = append(g.turns, "root "+dir)
	return viewRoot, nil
}

func (g *viewGit) RepoID(string) (string, error) { return "repo1", nil }

func (g *viewGit) Timeline(string) (workspace.Timeline, error) { return g.tl, nil }

func (g *viewGit) Turn(_ context.Context, _, _, record string) ([]gitwork.FileStat, bool, *gitwork.DiffResult, error) {
	g.turns = append(g.turns, "turn "+record)
	if err := g.errs[record]; err != nil {
		return nil, false, nil, err
	}
	return []gitwork.FileStat{{Path: "a.go", Added: 3, Deleted: 1}, {Path: "b.go", Added: 2}}, false, &gitwork.DiffResult{Text: sampleDiff}, nil
}

var viewDay = time.Date(2026, 12, 20, 14, 0, 0, 0, time.Local)

func viewTimeline(name string) workspace.Timeline {
	at := func(min int) time.Time { return viewDay.Add(time.Duration(min) * time.Minute) }
	return workspace.Timeline{Version: 1, Trees: []workspace.TurnTree{{Root: viewRoot, NextSeq: 6, Turns: []workspace.TurnEntry{
		{Seq: 1, At: at(2), Kind: workspace.TurnKindTurn, Record: "r1", Working: []string{name}, Attribution: workspace.TurnOnly},
		{Seq: 2, At: at(9), Kind: workspace.TurnKindTurn, Record: "r2", Working: []string{"zed"}, Attribution: workspace.TurnOnly},
		{Seq: 3, At: at(15), Kind: workspace.TurnKindGap, Record: "r3", Attribution: workspace.TurnUnclear, Notes: []string{"changed while no agent was working"}},
		{Seq: 4, At: at(30), Kind: workspace.TurnKindTurn, Record: "r4", Working: []string{name, "zed"}, Attribution: workspace.TurnShared},
		{Seq: 5, At: at(40), Kind: workspace.TurnKindTurn, Record: "r5", Working: []string{name}, Attribution: workspace.TurnUnclear,
			Notes:      []string{"may include edits made just before it started"},
			LeftOut:    []workspace.TurnLeftOut{{Path: "big.bin", Why: "over 5 MB"}},
			Incomplete: &workspace.TurnIncomplete{Files: 2, Start: at(38), End: at(40)}},
	}}}}
}

func turnViewRig(t *testing.T, worktree bool) (*diffRig, *viewGit) {
	t.Helper()
	r := newDiffRig(t, worktree)
	if !worktree {
		r.node.ClaudeCwd = r.s.agents.Sessions[0].Cwd
	}
	row, ok := r.s.CursorRow()
	if !ok {
		t.Fatal("no cursor row")
	}
	g := &viewGit{diffOps: &notesDiffGit{fakeDiffGit: r.g, text: sampleDiff}, tl: viewTimeline(firstText(row.Name, row.Key)), errs: map[string]error{}}
	r.s.SetDiffOps(g)
	return r, g
}

func (r *diffRig) toTurns(t *testing.T) {
	t.Helper()
	for i := 0; i < 6 && r.s.agents.Diff.Mode != diffTurns; i++ {
		r.d(t)
	}
	if r.s.agents.Diff.Mode != diffTurns {
		t.Fatal("D never reached the turns")
	}
}

func (r *diffRig) turnsPane() string {
	p, _ := r.s.diffPane(120, 40)
	return ansi.Strip(p)
}

func TestDOnAWorktreeAgentCyclesForkBaseTurnsAndBack(t *testing.T) {
	r, g := turnViewRig(t, true)
	r.d(t)
	r.d(t)
	if len(g.turns) != 0 {
		t.Fatalf("turns were read before the third D: %v", g.turns)
	}
	r.d(t)
	pane := r.turnsPane()
	for _, want := range []string{"turn 4 of 4", "not captured: big.bin (over 5 MB)", "incomplete: 2 files", "unclear", "may include edits made just before it started", "a.go  +3 -1", "can't see edits you make yourself"} {
		if !strings.Contains(pane, want) {
			t.Errorf("latest turn lacks %q:\n%s", want, pane)
		}
	}
	if got := strings.Join(g.turns, "|"); got != "root /home/worktrees/p1/w|turn r5" && got != "root "+r.s.agents.Sessions[0].Cwd+"|turn r5" {
		t.Errorf("turns asked for %q", got)
	}
	r.d(t)
	if _, on := r.s.diffPane(120, 40); on {
		t.Error("the fourth D left the turns on")
	}
}

func TestBracketsStepThroughAnAgentsTurnsAndGaps(t *testing.T) {
	r, _ := turnViewRig(t, true)
	r.toTurns(t)
	r.press(t, "[")
	pane := r.turnsPane()
	if !strings.Contains(pane, "turn 3 of 4") || !strings.Contains(pane, "shared with zed (view only)") || !strings.Contains(pane, "+5 -1") && !strings.Contains(pane, "2 files +5 -1") {
		t.Errorf("one step back is not the shared turn:\n%s", pane)
	}
	r.press(t, "[")
	pane = r.turnsPane()
	if !strings.Contains(pane, "gap 2 of 4") || !strings.Contains(pane, "changed while no agent was working") {
		t.Errorf("two steps back is not the gap entry:\n%s", pane)
	}
	if r.s.agents.Diff.Turn.Dim != true {
		t.Error("a gap entry is not dim")
	}
	r.press(t, "[")
	if pane = r.turnsPane(); !strings.Contains(pane, "turn 1 of 4") || !strings.Contains(pane, "only ") {
		t.Errorf("three steps back is not the first turn:\n%s", pane)
	}
	r.h.notice = ""
	r.press(t, "[")
	if !strings.Contains(r.h.notice, "oldest") || !strings.Contains(r.turnsPane(), "turn 1 of 4") {
		t.Errorf("past the oldest: notice %q", r.h.notice)
	}
	r.press(t, "]", "]", "]")
	r.h.notice = ""
	r.press(t, "]")
	if !strings.Contains(r.h.notice, "latest") || !strings.Contains(r.turnsPane(), "turn 4 of 4") {
		t.Errorf("past the latest: notice %q", r.h.notice)
	}
}

func TestBracketsAreNotTheTurnKeysOutsideTheTurnsView(t *testing.T) {
	r, g := turnViewRig(t, true)
	r.d(t)
	r.press(t, "[", "]")
	if len(g.turns) != 0 || r.s.agents.Diff.Mode != diffFork {
		t.Errorf("a bracket changed the fork-point view: mode %v, turns %v", r.s.agents.Diff.Mode, g.turns)
	}
}

func TestBracketsWithNoTurnsViewSayHowToGetThere(t *testing.T) {
	r, _ := turnViewRig(t, true)
	r.press(t, "[")
	if !strings.Contains(r.h.notice, "press D") {
		t.Errorf("[ with no diff said %q", r.h.notice)
	}
	r.h.notice = ""
	r.d(t)
	r.press(t, "]")
	if !strings.Contains(r.h.notice, "press D") {
		t.Errorf("] on the fork point's view said %q", r.h.notice)
	}
}

func TestTurnsOfAnAgentInASharedOrOutsideFolder(t *testing.T) {
	for _, outside := range []bool{false, true} {
		r, g := turnViewRig(t, false)
		if outside {
			r.node.Outside, r.node.Process.ClaudePID, r.node.Process.ClaudeStart = true, 4343, procA
		}
		r.d(t)
		if r.s.agents.Diff.Mode != diffHead {
			t.Fatalf("outside %v: first D is mode %v", outside, r.s.agents.Diff.Mode)
		}
		r.d(t)
		if pane := r.turnsPane(); !strings.Contains(pane, "turn 4 of 4") || len(g.turns) == 0 {
			t.Errorf("outside %v: second D has no turns:\n%s", outside, pane)
		}
		r.d(t)
		if _, on := r.s.diffPane(120, 40); on {
			t.Errorf("outside %v: third D left the turns on", outside)
		}
	}
}

func TestTurnsOfAgentsOfEveryProgramAreFoundByTheirRowName(t *testing.T) {
	for _, name := range []string{"cx1", "oc", "gk", "ag2", "mu", "A1"} {
		g := &viewGit{tl: viewTimeline(name), errs: map[string]error{}}
		msg := readTurn(context.Background(), g, turnQuery{dir: viewRoot, name: name, root: viewRoot})
		if msg.Err != nil || msg.Turn == nil || !strings.Contains(msg.Turn.Strip, "turn 4 of 4") || !strings.Contains(msg.Turn.Strip, "unclear") {
			t.Errorf("%s: %+v err %v", name, msg.Turn, msg.Err)
		}
		if len(msg.Turn.Seqs) != 4 {
			t.Errorf("%s: entries %v, want its three turns and the gap", name, msg.Turn.Seqs)
		}
	}
}

func TestAnAgentWithNoTurnsYetIsToldSo(t *testing.T) {
	r, g := turnViewRig(t, true)
	g.tl = viewTimeline("somebody else")
	g.tl.Trees[0].Turns = g.tl.Trees[0].Turns[:2]
	r.toTurns(t)
	pane := r.turnsPane()
	if !strings.Contains(pane, "No turns recorded for") || !strings.Contains(pane, "can't see edits you make yourself") {
		t.Errorf("no word that there are no turns:\n%s", pane)
	}
	r.h.notice = ""
	r.press(t, "[")
	if !strings.Contains(r.h.notice, "No turns") {
		t.Errorf("[ with no turns said %q", r.h.notice)
	}
	g.tl.Trees = nil
	r.toTurns(t)
	if pane := r.turnsPane(); !strings.Contains(pane, "No turns recorded for") {
		t.Errorf("a folder with no timeline:\n%s", pane)
	}
}

func TestATurnWhoseBlobsWerePrunedSaysSoInsteadOfADiff(t *testing.T) {
	r, g := turnViewRig(t, true)
	g.errs["r5"] = gitwork.ErrTurnSnapshotMissing
	r.toTurns(t)
	pane := r.turnsPane()
	if !strings.Contains(pane, "gone from Arbor's store") || strings.Contains(pane, "Can't read the diff") || !strings.Contains(pane, "turn 4 of 4") {
		t.Errorf("a pruned turn:\n%s", pane)
	}
	g.errs = map[string]error{}
	g.tl.Trees[0].Turns[4].Missing = true
	r.toTurns(t)
	if pane := r.turnsPane(); !strings.Contains(pane, "gone from Arbor's store") {
		t.Errorf("an entry marked missing:\n%s", pane)
	}
}

func TestAnEntryWithNoRecordHasNoDiffAndSaysWhy(t *testing.T) {
	r, g := turnViewRig(t, true)
	g.tl.Trees[0].Turns[4].Record = ""
	g.tl.Trees[0].Turns[4].Notes = []string{"the first snapshot of this folder, so this turn has no diff"}
	r.d(t)
	r.d(t)
	r.d(t)
	if pane := r.turnsPane(); !strings.Contains(pane, "This entry has no diff") || !strings.Contains(pane, "the first snapshot of this folder") {
		t.Errorf("no word on the missing diff:\n%s", pane)
	}
}

func TestANoteOnATurnNamesTheTurn(t *testing.T) {
	r, _ := turnViewRig(t, true)
	r.toTurns(t)
	r.press(t, "tab", "j", "enter", "why", "enter")
	notes := r.notes()
	if len(notes) != 1 || !strings.Contains(notes[0].Words, "turn 4") || !strings.Contains(notes[0].Words, "14:40") {
		t.Fatalf("the note's view in words: %+v", notes)
	}
	text := composeNotes(notes, "claude")
	if !strings.Contains(text, "from the diff of ") || !strings.Contains(text, "turn 4") {
		t.Errorf("the message does not name the turn:\n%s", text)
	}
	r.press(t, "[")
	if !r.s.NotesTakeKeys() || r.s.agents.Diff.Mode != diffTurns || !strings.Contains(r.turnsPane(), "turn 3 of 4") {
		t.Error("[ with the notes keys did not step to the turn before")
	}
}

func TestDLeavesATurnsViewThatHasNoLinesEvenWithTheNotesKeys(t *testing.T) {
	r, g := turnViewRig(t, true)
	g.tl.Trees = nil
	r.toTurns(t)
	r.press(t, "tab")
	if !r.s.NotesTakeKeys() {
		t.Fatal("Tab did not give the keys to the turns view")
	}
	r.press(t, "D")
	if r.s.agents.Diff.Mode != diffFork || !r.s.NotesTakeKeys() {
		t.Errorf("D: mode %v, keys %v; want the fork point with the keys kept", r.s.agents.Diff.Mode, r.s.NotesTakeKeys())
	}
}

func TestTypingBracketsInANoteDoesNotStepTurns(t *testing.T) {
	r, _ := turnViewRig(t, true)
	r.toTurns(t)
	r.press(t, "tab", "j", "enter", "[", "]", "x")
	if !strings.Contains(r.turnsPane(), "turn 4 of 4") {
		t.Errorf("brackets typed in a note moved the turn:\n%s", r.turnsPane())
	}
}

func TestADiffNoteViewCyclesIntoTurnsAndBack(t *testing.T) {
	r, _ := turnViewRig(t, true)
	r.d(t)
	r.press(t, "tab", "D")
	if r.s.agents.Diff.Mode != diffBase {
		t.Fatalf("D with the notes keys: mode %v, want the base branch", r.s.agents.Diff.Mode)
	}
	r.press(t, "D")
	if r.s.agents.Diff.Mode != diffTurns {
		t.Fatalf("D again: mode %v, want turns", r.s.agents.Diff.Mode)
	}
	r.press(t, "D")
	if r.s.agents.Diff.Mode != diffFork {
		t.Errorf("D from turns: mode %v, want the fork point", r.s.agents.Diff.Mode)
	}
}
