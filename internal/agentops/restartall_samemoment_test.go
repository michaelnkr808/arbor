package agentops

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type twoWindows struct {
	a   *foldRig
	stB *State
	hB  *fakeHost
}

func newTwoWindows(t *testing.T, mirrors map[string]int, rows func(r *foldRig) []RestartRow) *twoWindows {
	t.Helper()
	r := newFoldRig(t, true)
	home := workspace.Open(t.TempDir())
	r.h.home = home
	for name, pid := range mirrors {
		adoptedAgent(t, r.h, name, pid)
	}
	r.h.restartRows = rows(r)
	r.h.polled = true
	stB, hB := newState(t, newFakeProvider("x"))
	var err error
	if hB.tree, err = tree.NewManagerFromState(savedRecords(t, r.h)); err != nil {
		t.Fatal(err)
	}
	for name, pid := range mirrors {
		adoptedAgent(t, hB, name, pid)
	}
	hB.home, hB.projectPath, hB.ws, hB.provider, hB.server = home, r.repo, r.h.ws, r.h.provider, r.h.server
	hB.restartRows = append([]RestartRow(nil), r.h.restartRows...)
	hB.polled = true
	return &twoWindows{a: r, stB: stB, hB: hB}
}

func savedRecords(t *testing.T, h *fakeHost) *tree.TreeState {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, h.tree.State()); err != nil {
		t.Fatal(err)
	}
	saved, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func readSaved(t *testing.T, into, from *fakeHost) {
	t.Helper()
	st := into.tree.State()
	for id, f := range savedRecords(t, from).Nodes {
		if f.Type != tree.NodeAgent {
			continue
		}
		if o := st.Nodes[id]; o != nil {
			parent, kids := o.ParentID, o.ChildrenIDs
			*o = *f
			o.ParentID, o.ChildrenIDs = parent, kids
			continue
		}
		c := *f
		c.ParentID, c.ChildrenIDs = tree.RootID, nil
		st.Nodes[id] = &c
		st.Nodes[tree.RootID].ChildrenIDs = append(st.Nodes[tree.RootID].ChildrenIDs, id)
	}
}

func (w *twoWindows) readRecordsAgain(t *testing.T) {
	t.Helper()
	readSaved(t, w.hB, w.a.h)
}

func (w *twoWindows) beginBoth(t *testing.T) {
	t.Helper()
	w.a.beginRestart(t)
	drain(t, w.stB, w.stB.beginRestartAll(false))
	if !w.stB.AgentFoldOpen() {
		t.Fatalf("no :restart pane in window B: %q", w.hB.notice)
	}
}

func (w *twoWindows) pressB(t *testing.T, k string) {
	t.Helper()
	drain(t, w.stB, w.stB.ConfirmKey(keyOf(k)))
}

func adoptedAgent(t *testing.T, h *fakeHost, name string, pid int) *tree.Node {
	t.Helper()
	n, err := h.tree.AddAgentNode(tree.RootID, name, tree.NodeAgent, "claude:"+name)
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.AgentRuntime, n.Outside = name, tree.RuntimeClaude, true
	n.Process.ClaudePID, n.Process.ClaudeStart = pid, "start-"+name
	return n
}

func checkNoFalseLine(t *testing.T, window, notice string) {
	t.Helper()
	for _, bad := range []string{"Failed", "paused meanwhile", "w on its row", "can't read how it was started", "not stopped"} {
		if strings.Contains(notice, bad) {
			t.Errorf("window %s says %q, which has %q in it", window, notice, bad)
		}
	}
}

func TestTwoWindowsRestartOneAgentAtOnce(t *testing.T) {
	w := newTwoWindows(t, nil, func(r *foldRig) []RestartRow { return []RestartRow{ownRestartRow(r)} })
	w.beginBoth(t)
	var during string
	w.a.h.duringStart = func() {
		w.readRecordsAgain(t)
		w.pressB(t, "y")
		during = w.hB.notice
	}
	w.a.press(t, "y")
	if len(w.a.h.resumes) != 1 || len(w.hB.resumes) != 0 || len(w.hB.stopCalls) != 0 {
		t.Fatalf("starts: A %v, B %v; B's stops %v", w.a.h.resumes, w.hB.resumes, w.hB.stopCalls)
	}
	if !strings.Contains(w.a.h.notice, "Restarted 1 agent, continuing its own conversation") {
		t.Errorf("window A: %q", w.a.h.notice)
	}
	if during != "Nothing restarted here: own is being brought back in another window" {
		t.Errorf("window B: %q", during)
	}
	checkNoFalseLine(t, "B", during)
}

func TestTwoWindowsTheOtherFinishedFirst(t *testing.T) {
	w := newTwoWindows(t, nil, func(r *foldRig) []RestartRow { return []RestartRow{ownRestartRow(r)} })
	w.beginBoth(t)
	w.a.press(t, "y")
	w.readRecordsAgain(t)
	w.pressB(t, "y")
	if len(w.a.h.resumes) != 1 || len(w.hB.resumes) != 0 || len(w.hB.stopCalls) != 0 {
		t.Fatalf("starts: A %v, B %v; B's stops %v", w.a.h.resumes, w.hB.resumes, w.hB.stopCalls)
	}
	if w.hB.notice != "Nothing restarted here: own was already brought back in another window" {
		t.Errorf("window B: %q", w.hB.notice)
	}
	checkNoFalseLine(t, "B", w.hB.notice)
}

func twoAdopted(t *testing.T) *twoWindows {
	t.Helper()
	w := newTwoWindows(t, map[string]int{"alpha": 101, "beta": 102}, func(r *foldRig) []RestartRow {
		return []RestartRow{restartRow("alpha", 101), restartRow("beta", 102)}
	})
	launches := map[int]RestartLaunch{101: {Model: "fable"}, 102: {Model: "fable"}}
	w.a.h.launches, w.hB.launches = launches, launches
	return w
}

func keepsOf(h *fakeHost) []string {
	var out []string
	for _, k := range h.keeps {
		out = append(out, k.Name)
	}
	return out
}

func checkEachOnce(t *testing.T, w *twoWindows) {
	t.Helper()
	starts := map[string]int{}
	for _, n := range append(keepsOf(w.a.h), keepsOf(w.hB)...) {
		starts[n]++
	}
	if starts["t-alpha"] != 1 || starts["t-beta"] != 1 || len(starts) != 2 {
		t.Errorf("starts by name: %v (A %v, B %v)", starts, keepsOf(w.a.h), keepsOf(w.hB))
	}
	stops := map[int]int{}
	for _, s := range append(append([]outsideStopCall(nil), w.a.h.outsideStops...), w.hB.outsideStops...) {
		stops[s.PID]++
	}
	if stops[101] != 1 || stops[102] != 1 || len(stops) != 2 {
		t.Errorf("stops by pid: %v", stops)
	}
}

func TestTwoWindowsRestartSeveralAgentsAtOnce(t *testing.T) {
	w := twoAdopted(t)
	w.beginBoth(t)
	var during string
	first := true
	w.a.h.duringStart = func() {
		if !first {
			return
		}
		first = false
		w.readRecordsAgain(t)
		w.pressB(t, "y")
		during = w.hB.notice
		readSaved(t, w.a.h, w.hB)
	}
	w.a.press(t, "y")
	checkEachOnce(t, w)
	if want := "Restarted 1 agent, continuing its own conversation; beta was already brought back in another window"; w.a.h.notice != want {
		t.Errorf("window A: %q, want %q", w.a.h.notice, want)
	}
	if want := "Restarted 1 agent, continuing its own conversation; alpha is being brought back in another window"; during != want {
		t.Errorf("window B: %q, want %q", during, want)
	}
	checkNoFalseLine(t, "A", w.a.h.notice)
	checkNoFalseLine(t, "B", during)
}

func TestTwoWindowsAnswerTheMCPOfferAtOnce(t *testing.T) {
	w := twoAdopted(t)
	keys := []string{"claude:alpha", "claude:beta"}
	picksA, _, _ := w.a.st.PlanRestartKeys(keys)
	picksB, _, _ := w.stB.PlanRestartKeys(keys)
	if len(picksA) != 2 || len(picksB) != 2 {
		t.Fatalf("planned: A %v, B %v", picksA, picksB)
	}
	var during string
	first := true
	w.a.h.duringStart = func() {
		if !first {
			return
		}
		first = false
		w.readRecordsAgain(t)
		w.hB.launchWhy = map[int]string{101: "can't read how it was started"}
		cmd, _ := w.stB.RestartKeysNow(picksB, nil)
		drain(t, w.stB, cmd)
		during = w.hB.notice
		readSaved(t, w.a.h, w.hB)
	}
	cmd, started := w.a.st.RestartKeysNow(picksA, nil)
	if !started {
		t.Fatalf("window A started nothing: %q", w.a.h.notice)
	}
	drain(t, w.a.st, cmd)
	checkEachOnce(t, w)
	if want := "Restarted 1 agent, continuing its own conversation; beta was already brought back in another window"; w.a.h.notice != want {
		t.Errorf("window A: %q, want %q", w.a.h.notice, want)
	}
	if want := "Restarted 1 agent, continuing its own conversation; alpha is being brought back in another window"; during != want {
		t.Errorf("window B: %q, want %q", during, want)
	}
	checkNoFalseLine(t, "A", w.a.h.notice)
	checkNoFalseLine(t, "B", during)
}

func TestTheMCPOfferAfterAnotherWindowRestartedTheAgent(t *testing.T) {
	w := newTwoWindows(t, map[string]int{"alpha": 101}, func(r *foldRig) []RestartRow {
		return []RestartRow{restartRow("alpha", 101)}
	})
	launches := map[int]RestartLaunch{101: {Model: "fable"}}
	w.a.h.launches, w.hB.launches = launches, launches
	keys := []string{"claude:alpha"}
	picksA, _, _ := w.a.st.PlanRestartKeys(keys)
	picksB, _, _ := w.stB.PlanRestartKeys(keys)
	cmd, _ := w.a.st.RestartKeysNow(picksA, nil)
	drain(t, w.a.st, cmd)
	w.readRecordsAgain(t)
	w.hB.launchWhy = map[int]string{101: "can't read how it was started"}
	cmd, started := w.stB.RestartKeysNow(picksB, nil)
	drain(t, w.stB, cmd)
	if started || len(w.hB.keeps) != 0 || len(w.hB.outsideStops) != 0 {
		t.Fatalf("window B started %v: keeps %v stops %v", started, w.hB.keeps, w.hB.outsideStops)
	}
	if w.hB.notice != "Nothing restarted here: alpha was already brought back in another window" {
		t.Errorf("window B: %q", w.hB.notice)
	}
}

func TestAPauseByAPersonInAnotherWindowIsStillSaid(t *testing.T) {
	w := newTwoWindows(t, map[string]int{"alpha": 101}, func(r *foldRig) []RestartRow {
		return []RestartRow{ownRestartRow(r), restartRow("alpha", 101)}
	})
	w.a.h.launches = map[int]RestartLaunch{101: {Model: "fable"}}
	w.a.beginRestart(t)
	w.a.h.tree.Get(w.a.child.ID).Paused = true
	w.a.press(t, "y")
	want := "Restarted 1 of 2 agents. Failed: own (it was paused meanwhile (maybe in another window); w on its row brings it back)"
	if w.a.h.notice != want {
		t.Errorf("notice %q, want %q", w.a.h.notice, want)
	}
}

func TestAnUnreadableLaunchIsStillSaidWithAnotherWindowOpen(t *testing.T) {
	w := twoAdopted(t)
	keys := []string{"claude:alpha", "claude:beta"}
	picks, _, _ := w.a.st.PlanRestartKeys(keys)
	w.a.h.launchWhy = map[int]string{101: "can't read how it was started"}
	cmd, _ := w.a.st.RestartKeysNow(picks, nil)
	drain(t, w.a.st, cmd)
	if want := "Restarted 1 of 2 agents, continuing its own conversation; not restarted: alpha (can't read how it was started)"; w.a.h.notice != want {
		t.Errorf("several: %q, want %q", w.a.h.notice, want)
	}

	w = twoAdopted(t)
	picks, _, _ = w.a.st.PlanRestartKeys(keys[:1])
	w.a.h.launchWhy = map[int]string{101: "can't read how it was started"}
	cmd, _ = w.a.st.RestartKeysNow(picks, nil)
	drain(t, w.a.st, cmd)
	if want := "Nothing was restarted: alpha (can't read how it was started)"; w.a.h.notice != want {
		t.Errorf("one: %q, want %q", w.a.h.notice, want)
	}
}

func TestTwoWindowsRestartOneAgentArborDidNotStartAtOnce(t *testing.T) {
	w := newTwoWindows(t, map[string]int{"alpha": 101}, func(r *foldRig) []RestartRow {
		return []RestartRow{restartRow("alpha", 101)}
	})
	launches := map[int]RestartLaunch{101: {Model: "fable"}}
	w.a.h.launches, w.hB.launches = launches, launches
	w.beginBoth(t)
	var during string
	w.a.h.duringStart = func() {
		w.readRecordsAgain(t)
		w.pressB(t, "y")
		during = w.hB.notice
	}
	w.a.press(t, "y")
	if len(w.a.h.keeps) != 1 || len(w.hB.keeps) != 0 || len(w.hB.outsideStops) != 0 {
		t.Fatalf("starts: A %v, B %v; B's stops %v", w.a.h.keeps, w.hB.keeps, w.hB.outsideStops)
	}
	if !strings.Contains(w.a.h.notice, "Restarted 1 agent, continuing its own conversation") {
		t.Errorf("window A: %q", w.a.h.notice)
	}
	if during != "Nothing restarted here: alpha is being brought back in another window" {
		t.Errorf("window B: %q", during)
	}
	checkNoFalseLine(t, "B", during)
}
