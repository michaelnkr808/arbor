package agentsview

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type fakeUndo struct {
	plans, runs []turnUndoReq
	planMsg     turnUndoMsg
	runMsg      turnUndoMsg
}

func (f *fakeUndo) plan(_ context.Context, r turnUndoReq) turnUndoMsg {
	f.plans = append(f.plans, r)
	return f.planMsg
}

func (f *fakeUndo) run(_ context.Context, r turnUndoReq) turnUndoMsg {
	f.runs = append(f.runs, r)
	return f.runMsg
}

func undoPlanOf(paths ...string) *gitwork.TurnUndoPlan {
	p := &gitwork.TurnUndoPlan{Root: viewRoot, Diff: &gitwork.DiffResult{}}
	for _, path := range paths {
		p.Files = append(p.Files, gitwork.TurnUndoFile{Path: path, Action: gitwork.TurnUndoRestore, NowMode: "100644", Now: "aa", WantMode: "100644", Want: "bb"})
		p.Diff.Text += "diff --git a/" + path + " b/" + path + "\n--- a/" + path + "\n+++ b/" + path + "\n@@ -1 +1 @@\n-agent\n+before\n"
	}
	return p
}

func undoRig(t *testing.T) (*diffRig, *fakeUndo) {
	t.Helper()
	r, _ := turnViewRig(t, true)
	r.toTurns(t)
	f := &fakeUndo{planMsg: turnUndoMsg{plan: undoPlanOf("a.go"), commits: []string{"abc1234 agent commit"}}}
	r.s.agents.Undo.ops = f
	return r, f
}

func TestUndoKeyShowsAPreviewAndNKeepsTheFolder(t *testing.T) {
	r, f := undoRig(t)
	r.press(t, "u")
	if len(f.plans) != 0 {
		t.Fatal("u on the list planned an undo; it is the list's own key there")
	}
	r.press(t, "tab", "u")
	if len(f.plans) != 1 || f.plans[0].cur != 5 || f.plans[0].roll || !strings.Contains(f.plans[0].words, "turn 4") {
		t.Fatalf("plans %+v", f.plans)
	}
	pane := r.pane()
	for _, want := range []string{"preview: undo of", "1 restored", "0 refused", "a.go", "-agent", "+before", "the commit abc1234 agent commit stays", "y: undo now"} {
		if !strings.Contains(pane, want) {
			t.Errorf("preview lacks %q:\n%s", want, pane)
		}
	}
	if !strings.Contains(r.h.notice, "y changes 1 file") {
		t.Errorf("notice %q", r.h.notice)
	}
	r.press(t, "j", "D", "[")
	if r.s.agents.Undo.phase != undoAsking || !strings.Contains(r.h.notice, "y undoes it") {
		t.Fatalf("other keys during the question: phase %v notice %q", r.s.agents.Undo.phase, r.h.notice)
	}
	r.press(t, "n")
	if len(f.runs) != 0 || !strings.Contains(r.h.notice, "Nothing undone") || !strings.Contains(r.pane(), "turn 4 of 4") {
		t.Fatalf("n: runs %d notice %q\n%s", len(f.runs), r.h.notice, r.pane())
	}
	r.press(t, "b")
	if len(f.plans) != 2 || !f.plans[1].roll {
		t.Fatalf("b did not ask for a roll back: %+v", f.plans)
	}
	if pane := r.pane(); !strings.Contains(pane, "roll back to before") {
		t.Errorf("roll back preview:\n%s", pane)
	}
	r.press(t, "esc")
	if r.s.agents.Undo.phase != undoIdle || !strings.Contains(r.pane(), "turn 4 of 4") {
		t.Fatalf("Esc: phase %v", r.s.agents.Undo.phase)
	}
}

func TestUndoYRunsTheUndoAndOffersOneLineToTheAgent(t *testing.T) {
	r, f := undoRig(t)
	f.runMsg = turnUndoMsg{result: &gitwork.TurnUndoResult{Done: []string{"a.go"}}}
	r.press(t, "tab", "u", "y")
	if len(f.runs) != 1 || f.runs[0].preview != f.planMsg.plan {
		t.Fatalf("runs %+v", f.runs)
	}
	if !strings.Contains(r.h.notice, "Undone: 1 file") || !strings.Contains(r.h.notice, "y sends: I undid your turn 4 in this folder: a.go is back as it was before it.") || strings.Contains(r.s.agents.Undo.line, "'s turn") {
		t.Fatalf("after the undo: %q", r.h.notice)
	}
	if r.s.agents.Undo.phase != undoOffering {
		t.Fatalf("phase %v", r.s.agents.Undo.phase)
	}
	r.press(t, "n")
	if r.s.agents.Undo.phase != undoIdle || r.h.notice != "Nothing sent" {
		t.Fatalf("n on the offer: %v %q", r.s.agents.Undo.phase, r.h.notice)
	}
	r.press(t, "u", "y", "y")
	if r.s.agents.Undo.phase != undoIdle || strings.Contains(r.h.notice, "y sends") {
		t.Fatalf("y on the offer did not send: %v %q", r.s.agents.Undo.phase, r.h.notice)
	}
}

func TestUndoStopsAndReportsWhatWasDone(t *testing.T) {
	r, f := undoRig(t)
	f.runMsg = turnUndoMsg{result: &gitwork.TurnUndoResult{Done: []string{"a.go"}, Stopped: "b.go", Why: "it changed while being undone", KeptAside: []string{".arbor-undo-x-1.old"}}}
	r.press(t, "tab", "u", "y")
	for _, want := range []string{"stopped at b.go", "it changed while being undone", "Done before it: a.go", "kept aside", ".arbor-undo-x-1.old",
		"y sends: I partly undid your turn 4 in this folder: a.go is back as it was before it; these files were left as they are: b.go."} {
		if !strings.Contains(r.h.notice, want) {
			t.Errorf("notice lacks %q: %q", want, r.h.notice)
		}
	}
}

func TestUndoRefusals(t *testing.T) {
	r, f := undoRig(t)
	f.planMsg = turnUndoMsg{plan: &gitwork.TurnUndoPlan{Root: viewRoot, Files: undoPlanOf("a.go").Files, Changed: []string{"a.go"}}}
	r.press(t, "tab", "u")
	if !strings.Contains(r.h.notice, "changed since the turn") || r.s.agents.Undo.phase != undoIdle || !strings.Contains(r.pane(), "turn 4 of 4") {
		t.Fatalf("changed since: %q", r.h.notice)
	}
	f.planMsg = turnUndoMsg{why: "Nothing undone: this turn overlapped another agent's work, so it is view only"}
	r.press(t, "u")
	if !strings.Contains(r.h.notice, "view only") {
		t.Fatalf("shared: %q", r.h.notice)
	}
	f.planMsg = turnUndoMsg{plan: &gitwork.TurnUndoPlan{Root: viewRoot, Refused: []gitwork.TurnLeftOut{{Path: "sub", Reason: "not captured: submodule"}}}}
	r.press(t, "u")
	if !strings.Contains(r.h.notice, "won't touch any file") || !strings.Contains(r.h.notice, "submodule") {
		t.Fatalf("all refused: %q", r.h.notice)
	}
	r.s.agents.Sessions[0].State = claudecode.StateWorking
	n := len(f.plans)
	r.press(t, "u")
	if len(f.plans) != n || !strings.Contains(r.h.notice, "is working or waiting for you") {
		t.Fatalf("working agent: plans %d notice %q", len(f.plans)-n, r.h.notice)
	}
	r.s.agents.Sessions[0].State = claudecode.StateIdle
	f.planMsg = turnUndoMsg{plan: undoPlanOf("a.go")}
	r.press(t, "u")
	r.s.agents.Sessions[0].State = claudecode.StateNeedsYou
	r.press(t, "y")
	if len(f.runs) != 0 || !strings.Contains(r.h.notice, "waiting for you") {
		t.Fatalf("an agent that needs you at y: runs %d notice %q", len(f.runs), r.h.notice)
	}
}

func TestUndoRangeRefusesWhatMayNotBeUndone(t *testing.T) {
	tl := viewTimeline("fa")
	cases := []struct {
		cur  int
		roll bool
		why  string
	}{
		{1, false, ""},
		{2, false, ""},
		{3, false, "no agent was working"},
		{4, false, "view only"},
		{5, false, "can't tell for sure"},
		{1, true, "a later entry (an agent at 14:15)"},
		{9, false, "no longer in Arbor's timeline"},
	}
	for _, c := range cases {
		recs, _, _, _, why := undoRange(tl, viewRoot, c.cur, c.roll)
		if c.why == "" && (why != "" || len(recs) != 1) || c.why != "" && !strings.Contains(why, c.why) {
			t.Errorf("turn %d roll %v: records %v why %q", c.cur, c.roll, recs, why)
		}
	}
	tl.Trees[0].Turns[0].Missing = true
	if _, _, _, _, why := undoRange(tl, viewRoot, 1, false); !strings.Contains(why, "gone") {
		t.Errorf("missing snapshot: %q", why)
	}
	tl.Trees[0].Turns[1].Record = ""
	if _, _, _, _, why := undoRange(tl, viewRoot, 2, false); !strings.Contains(why, "nothing in the folder changed") {
		t.Errorf("no record: %q", why)
	}
	left := viewTimeline("fa")
	left.Trees[0].Turns[1].LeftOut = []workspace.TurnLeftOut{{Path: "big.bin", Why: "over 5 MB"}}
	if _, l, _, _, _ := undoRange(left, viewRoot, 2, false); len(l) != 1 || l[0].Path != "big.bin" {
		t.Errorf("left out paths %+v", l)
	}
}

func undoGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func undoWrite(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func undoRead(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return "(absent)"
	}
	return string(b)
}

type undoRepo struct {
	ws     *workspace.Workspace
	root   string
	repoID string
}

func newUndoRepo(t *testing.T, ws *workspace.Workspace) *undoRepo {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	undoGit(t, root, "init", "-q", "-b", "main")
	undoWrite(t, filepath.Join(root, "f.txt"), "before\n")
	undoWrite(t, filepath.Join(root, "k.txt"), "keep\n")
	undoGit(t, root, "add", "-A")
	undoGit(t, root, "commit", "-q", "-m", "init")
	id, err := turnRepoID(root)
	if err != nil {
		t.Fatal(err)
	}
	return &undoRepo{ws: ws, root: root, repoID: id}
}

func (u *undoRepo) agentTurn(t *testing.T, name string, edit func()) int {
	t.Helper()
	ctx := context.Background()
	w, ok, err := u.ws.HoldTurnsLock()
	if err != nil || !ok {
		t.Fatalf("turns.lock: %v %v", ok, err)
	}
	defer w.Release()
	g, err := gitwork.New(u.ws.Home())
	if err != nil {
		t.Fatal(err)
	}
	st, err := g.OpenTurnStore(ctx, u.repoID, u.root)
	if err != nil {
		t.Fatal(err)
	}
	tl, err := u.ws.ReadTimeline(u.repoID)
	if err != nil {
		t.Fatal(err)
	}
	base, _ := lastBase(tl, u.root)
	if base == "" {
		c, err := st.Capture(ctx, u.root, "")
		if err != nil {
			t.Fatal(err)
		}
		seq, _ := w.NextTurnSeq(u.repoID, u.root)
		if err := w.AppendTurn(u.repoID, u.root, workspace.TurnEntry{Seq: seq, At: time.Now(), Kind: workspace.TurnKindTurn, BaseTree: c.Base,
			Trigger: workspace.TurnTrigger{Agent: name, Edge: workspace.TurnEdgeStart}, Attribution: workspace.TurnUnclear, Working: []string{name}}); err != nil {
			t.Fatal(err)
		}
		base = c.Base
	}
	edit()
	c, err := st.Capture(ctx, u.root, base)
	if err != nil {
		t.Fatal(err)
	}
	seq, _ := w.NextTurnSeq(u.repoID, u.root)
	ref := gitwork.TurnRefName(u.root, seq)
	if err := st.UpdateTurnRef(ctx, ref, c.Record); err != nil {
		t.Fatal(err)
	}
	if err := w.AppendTurn(u.repoID, u.root, workspace.TurnEntry{Seq: seq, At: time.Now(), Kind: workspace.TurnKindTurn, BaseTree: c.Base, Record: c.Record, Ref: ref,
		Trigger: workspace.TurnTrigger{Agent: name, Edge: workspace.TurnEdgeEnd}, Attribution: workspace.TurnOnly, Working: []string{name}}); err != nil {
		t.Fatal(err)
	}
	return seq
}

func (u *undoRepo) last(t *testing.T) workspace.TurnEntry {
	t.Helper()
	tl, err := u.ws.ReadTimeline(u.repoID)
	if err != nil {
		t.Fatal(err)
	}
	turns := tl.Trees[0].Turns
	return turns[len(turns)-1]
}

func TestEngineUndoRecordsItselfAndCanBeUndone(t *testing.T) {
	ctx := context.Background()
	ws := workspace.Open(t.TempDir())
	u := newUndoRepo(t, ws)
	seq := u.agentTurn(t, "fa", func() {
		undoWrite(t, filepath.Join(u.root, "f.txt"), "agent\n")
		_ = os.Remove(filepath.Join(u.root, "k.txt"))
		undoWrite(t, filepath.Join(u.root, "n.txt"), "new\n")
	})
	o := engineUndo{e: newTurnEngine(ws, nil)}
	r := turnUndoReq{key: "claude:fa", name: "fa", dir: u.root, root: u.root, cur: seq, words: "fa's turn 1"}
	pm := o.plan(ctx, r)
	if pm.err != nil || pm.why != "" || len(pm.plan.Files) != 3 {
		t.Fatalf("plan: %+v", pm)
	}
	undoWrite(t, filepath.Join(u.root, "other.txt"), "made by the person meanwhile\n")
	r.preview = pm.plan
	rm := o.run(ctx, r)
	if rm.err != nil || rm.result == nil || len(rm.result.Done) != 3 {
		t.Fatalf("run: %+v err %v", rm, rm.err)
	}
	if undoRead(filepath.Join(u.root, "f.txt")) != "before\n" || undoRead(filepath.Join(u.root, "k.txt")) != "keep\n" || undoRead(filepath.Join(u.root, "n.txt")) != "(absent)" {
		t.Fatal("the folder is not back to before the turn")
	}
	if undoRead(filepath.Join(u.root, "other.txt")) == "(absent)" {
		t.Fatal("the undo removed a file the turn did not make")
	}
	tl, _ := ws.ReadTimeline(u.repoID)
	turns := tl.Trees[0].Turns
	gap, undo := turns[len(turns)-2], turns[len(turns)-1]
	if gap.Kind != workspace.TurnKindGap || !strings.Contains(strings.Join(gap.Notes, ";"), turnNoteBeforeUndo) {
		t.Fatalf("no snapshot before the undo: %+v", gap)
	}
	if undo.Trigger.Agent != turnUndoBy || undo.Attribution != workspace.TurnOnly || undo.Record == "" ||
		!strings.Contains(strings.Join(undo.Notes, ";"), "undo of fa's turn 1, by you") || strings.Join(undo.Working, ",") != "fa" || strings.Join(undo.WorkingKeys, ",") != "claude:fa" {
		t.Fatalf("undo entry %+v", undo)
	}

	r2 := turnUndoReq{name: "fa", dir: u.root, root: u.root, cur: undo.Seq, words: "the undo"}
	pm2 := o.plan(ctx, r2)
	if pm2.err != nil || pm2.why != "" {
		t.Fatalf("plan of the undo of the undo: %+v", pm2)
	}
	r2.preview = pm2.plan
	if rm2 := o.run(ctx, r2); rm2.err != nil || rm2.result == nil || rm2.result.Stopped != "" {
		t.Fatalf("undo of the undo: %+v", rm2)
	}
	if undoRead(filepath.Join(u.root, "f.txt")) != "agent\n" || undoRead(filepath.Join(u.root, "k.txt")) != "(absent)" || undoRead(filepath.Join(u.root, "n.txt")) != "new\n" {
		t.Fatal("the undo of the undo did not bring the turn back")
	}
}

func TestEngineUndoDoesNothingWhenTheFolderChangedSinceThePreview(t *testing.T) {
	ctx := context.Background()
	ws := workspace.Open(t.TempDir())
	u := newUndoRepo(t, ws)
	seq := u.agentTurn(t, "fa", func() { undoWrite(t, filepath.Join(u.root, "f.txt"), "agent\n") })
	o := engineUndo{e: newTurnEngine(ws, nil)}
	r := turnUndoReq{name: "fa", dir: u.root, root: u.root, cur: seq, words: "fa's turn 1"}
	pm := o.plan(ctx, r)
	if pm.plan == nil || len(pm.plan.Changed) != 0 {
		t.Fatalf("plan %+v", pm)
	}
	undoWrite(t, filepath.Join(u.root, "f.txt"), "edited after the preview\n")
	r.preview = pm.plan
	rm := o.run(ctx, r)
	if rm.result != nil || !strings.Contains(rm.why, "changed since the preview") {
		t.Fatalf("run: %+v", rm)
	}
	if undoRead(filepath.Join(u.root, "f.txt")) != "edited after the preview\n" {
		t.Fatal("the new edit was lost")
	}
}

func TestEngineUndoRefusesWhileAnotherWindowKeepsTheTurns(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	u := newUndoRepo(t, ws)
	seq := u.agentTurn(t, "fa", func() { undoWrite(t, filepath.Join(u.root, "f.txt"), "agent\n") })
	w, ok, err := ws.HoldTurnsLock()
	if err != nil || !ok {
		t.Fatal(err)
	}
	defer w.Release()
	other := workspace.Open(ws.Home())
	o := engineUndo{e: newTurnEngine(other, nil)}
	pm := o.plan(context.Background(), turnUndoReq{name: "fa", dir: u.root, root: u.root, cur: seq})
	if pm.err == nil || !strings.Contains(pm.err.Error(), "another Arbor window") {
		t.Fatalf("plan while another window holds turns.lock: %+v", pm)
	}
}

func TestInterruptedUndoIsFinishedAtStartAndSaidOnce(t *testing.T) {
	s, h, _, _ := newState(t)
	u := newUndoRepo(t, h.ws)
	u.agentTurn(t, "fa", func() { undoWrite(t, filepath.Join(u.root, "f.txt"), "agent\n") })
	aside := filepath.Join(u.root, ".arbor-undo-x1-0.old")
	if err := os.Rename(filepath.Join(u.root, "f.txt"), aside); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(h.ws.TurnsDir(), u.repoID, "undo-x1.json")
	undoWrite(t, journal, `{"version":1,"id":"x1","root":"`+u.root+`","files":[{"path":"f.txt","temp":"`+filepath.Join(u.root, ".arbor-undo-x1-0.new")+`","displaced":"`+aside+`"}]}`)
	e := s.turnWatcher().engine
	w := e.holdWriter()
	if w == nil {
		t.Fatal("no turns.lock")
	}
	if _, err := e.prepare(context.Background(), w, u.repoID, u.root); err != nil {
		t.Fatal(err)
	}
	if undoRead(filepath.Join(u.root, "f.txt")) != "agent\n" || undoRead(aside) != "(absent)" || undoRead(journal) != "(absent)" {
		t.Fatal("the interrupted undo was not finished at start")
	}
	h.notice = ""
	s.watchTurns(ClaudePollMsg{At: time.Now()})
	if !strings.Contains(h.notice, "cut short") || !strings.Contains(h.notice, "f.txt") {
		t.Fatalf("notice %q", h.notice)
	}
	h.notice = ""
	s.watchTurns(ClaudePollMsg{At: time.Now()})
	if h.notice != "" {
		t.Fatalf("said twice: %q", h.notice)
	}
}

func TestUndoOfferAfterAPartialRollBackNeverSaysRolledBack(t *testing.T) {
	r, f := undoRig(t)
	f.planMsg = turnUndoMsg{plan: undoPlanOf("a.go", "b.go", "c.go")}
	f.runMsg = turnUndoMsg{result: &gitwork.TurnUndoResult{Done: []string{"a.go"}, Stopped: "b.go", Why: "it changed while being undone"}}
	r.press(t, "tab", "b", "y")
	want := "y sends: I partly undid your turn 4 and every later turn in this folder: a.go is back as it was before it; these files were left as they are: b.go, c.go."
	if !strings.Contains(r.h.notice, want) || strings.Contains(r.h.notice, "rolled") {
		t.Fatalf("notice %q", r.h.notice)
	}
}

func TestUndoRepairNoticeNeverWaitsForTheRepair(t *testing.T) {
	s, h, _, _ := newState(t)
	e := s.turnWatcher().engine
	e.prepMu.Lock()
	e.repairs["r1"] = workspace.TurnRepair{Undos: []string{"An undo in /x was cut short; put back as they were: f.txt"}}
	done := make(chan struct{})
	go func() {
		s.showTurnRepairs()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		e.prepMu.Unlock()
		t.Fatal("the UI waited for the repair's lock")
	}
	e.prepMu.Unlock()
	if h.notice != "" {
		t.Fatalf("said while the repair ran: %q", h.notice)
	}
	s.showTurnRepairs()
	if !strings.Contains(h.notice, "cut short") {
		t.Fatalf("not said once the repair was done: %q", h.notice)
	}
}

func TestEngineUndoOfTheOldestKeptTurnListsNoOlderCommits(t *testing.T) {
	ctx := context.Background()
	ws := workspace.Open(t.TempDir())
	u := newUndoRepo(t, ws)
	seq := u.agentTurn(t, "fa", func() { undoWrite(t, filepath.Join(u.root, "f.txt"), "agent\n") })
	tl, err := ws.ReadTimeline(u.repoID)
	if err != nil {
		t.Fatal(err)
	}
	tl.Trees[0].Turns = tl.Trees[0].Turns[1:]
	data, err := json.Marshal(tl)
	if err != nil {
		t.Fatal(err)
	}
	undoWrite(t, filepath.Join(ws.TurnsDir(), u.repoID, "timeline.json"), string(data))
	o := engineUndo{e: newTurnEngine(ws, nil)}
	pm := o.plan(ctx, turnUndoReq{name: "fa", dir: u.root, root: u.root, cur: seq})
	if pm.err != nil || pm.why != "" || pm.plan == nil {
		t.Fatalf("plan: %+v", pm)
	}
	if len(pm.commits) != 0 {
		t.Fatalf("the preview names commits made before the turn: %v", pm.commits)
	}
}

func TestEngineUndoRefusesWhenAnAgentStartsWorkingBeforeTheWrite(t *testing.T) {
	ctx := context.Background()
	ws := workspace.Open(t.TempDir())
	u := newUndoRepo(t, ws)
	seq := u.agentTurn(t, "fa", func() { undoWrite(t, filepath.Join(u.root, "f.txt"), "agent\n") })
	o := engineUndo{e: newTurnEngine(ws, nil)}
	r := turnUndoReq{name: "fa", dir: u.root, root: u.root, cur: seq}
	pm := o.plan(ctx, r)
	if pm.plan == nil {
		t.Fatalf("plan %+v", pm)
	}
	o.e.mu.Lock()
	o.e.trees[u.root] = &turnTree{root: u.root, repoID: u.repoID, open: map[string]string{"claude:fb": "fb"}}
	o.e.mu.Unlock()
	r.preview = pm.plan
	rm := o.run(ctx, r)
	if rm.result != nil || !strings.Contains(rm.why, "fb started working") {
		t.Fatalf("run: %+v", rm)
	}
	if undoRead(filepath.Join(u.root, "f.txt")) != "agent\n" {
		t.Fatal("the undo wrote while an agent worked")
	}
}

func TestInterruptedUndoIsFinishedWhenArborStarts(t *testing.T) {
	s, h, _, _ := newState(t)
	u := newUndoRepo(t, h.ws)
	u.agentTurn(t, "fa", func() { undoWrite(t, filepath.Join(u.root, "f.txt"), "agent\n") })
	aside := filepath.Join(u.root, ".arbor-undo-x2-0.old")
	if err := os.Rename(filepath.Join(u.root, "f.txt"), aside); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(h.ws.TurnsDir(), u.repoID, "undo-x2.json")
	undoWrite(t, journal, `{"version":1,"id":"x2","root":"`+u.root+`","files":[{"path":"f.txt","temp":"`+filepath.Join(u.root, ".arbor-undo-x2-0.new")+`","displaced":"`+aside+`"}]}`)
	var run func(cmd tea.Cmd)
	run = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		if batch, ok := cmd().(tea.BatchMsg); ok {
			for _, c := range batch {
				run(c)
			}
		}
	}
	run(s.watchTurns(ClaudePollMsg{At: time.Now()}))
	if undoRead(filepath.Join(u.root, "f.txt")) != "agent\n" || undoRead(aside) != "(absent)" || undoRead(journal) != "(absent)" {
		t.Fatal("the interrupted undo was not finished when Arbor started")
	}
	h.notice = ""
	run(s.watchTurns(ClaudePollMsg{At: time.Now()}))
	if !strings.Contains(h.notice, "cut short") || !strings.Contains(h.notice, "f.txt") {
		t.Fatalf("notice %q", h.notice)
	}
	if s.repairTurnsAtStart() != nil {
		t.Fatal("the start repair ran twice")
	}
}

func TestUndoOfferAfterAnErrorPartwaySaysPartly(t *testing.T) {
	r, f := undoRig(t)
	f.planMsg = turnUndoMsg{plan: undoPlanOf("a.go", "b.go")}
	f.runMsg = turnUndoMsg{result: &gitwork.TurnUndoResult{Done: []string{"a.go"}}, err: errors.New("write Arbor's home: no space left on device")}
	r.press(t, "tab", "u", "y")
	want := "y sends: I partly undid your turn 4 in this folder: a.go is back as it was before it; these files were left as they are: b.go."
	if !strings.Contains(r.h.notice, want) || !strings.Contains(r.h.notice, "stopped partway: write Arbor's home") || strings.Contains(r.h.notice, "I undid") {
		t.Fatalf("notice %q", r.h.notice)
	}
}
