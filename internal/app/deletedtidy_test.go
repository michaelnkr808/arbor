package app

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type undoLine struct {
	Project string          `json:"project"`
	Why     string          `json:"why"`
	Record  json.RawMessage `json:"record"`
}

func undoLines(t *testing.T, ws *workspace.Workspace) []undoLine {
	t.Helper()
	f, err := os.Open(filepath.Join(ws.Home(), tracking.RemovedRecordsFile))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []undoLine
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var l undoLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		out = append(out, l)
	}
	return out
}

func saveDeletedRecord(t *testing.T, ws *workspace.Workspace, p workspace.Project, name string, change func(*tree.Node)) string {
	t.Helper()
	tm, err := OpenTree(ws.SessionPath(p.ID))
	if err != nil {
		t.Fatal(err)
	}
	n, err := tm.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.ClaudeName, n.AgentRuntime, n.Kept, n.ClaudeCwd = "term-conv-"+name, name, tree.RuntimeClaude, true, p.Path
	n.EndedByYou = true
	tracking.ClearProcess(n)
	if err := tm.MarkClaudeRemoved(n.ID); err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(n)
	}
	if err := tree.Save(ws.SessionPath(p.ID), tm.State()); err != nil {
		t.Fatal(err)
	}
	return n.ID
}

func recordOnDisk(t *testing.T, ws *workspace.Workspace, p workspace.Project, id string) *tree.Node {
	t.Helper()
	st, err := tree.Load(ws.SessionPath(p.ID))
	if err != nil {
		t.Fatal(err)
	}
	return st.Nodes[id]
}

func undoHolds(t *testing.T, ws *workspace.Workspace, p workspace.Project, id string) bool {
	t.Helper()
	for _, l := range undoLines(t, ws) {
		var r struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(l.Record, &r) == nil && r.ID == id && l.Project == p.ID && l.Why == tracking.DeletedWhy {
			return true
		}
	}
	return false
}

func TestAnAgentDeletedWithDIsGoneFromItsFileAfterTheNextStartAndKeptForUndo(t *testing.T) {
	sc := oneScene(t, 110, 34)
	m := sc.m
	n, err := m.tree.AddAgentNode(tree.RootID, "bright-moss", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime = "term-a", true, tree.RuntimeClaude
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.ResumeID = "bright-moss", "%1", 100, "conv-a"
	n.Paused = true
	m.persist()
	m.agents.SetCursorKey(agentsview.NodeRowKey(m.project.ID, n.ID))
	if !rowListed(m, "bright-moss") {
		t.Fatalf("no row for the agent: %v", rowNames(m))
	}
	m.View()
	press(m, "d")
	m.View()
	press(m, "y")
	if !n.EndedByYou {
		t.Fatalf("not deleted; notice %q", m.notice)
	}
	if recordOnDisk(t, m.ws, m.project, n.ID) == nil {
		t.Fatal("the record left the file at once; this test is about the next start")
	}

	again := openModel(t, m.ws, m.project, realDir(t))

	if recordOnDisk(t, m.ws, m.project, n.ID) != nil || again.tree.Get(n.ID) != nil {
		t.Errorf("the deleted agent's record is still saved after the next start")
	}
	if !undoHolds(t, m.ws, m.project, n.ID) {
		t.Errorf("no copy of the record in %s: %+v", tracking.RemovedRecordsFile, undoLines(t, m.ws))
	}
	if want := "Removed the leftover record of 1 agent deleted with d; a copy is in " + tracking.RemovedRecordsFile + " in Arbor's home"; again.notice != want {
		t.Errorf("notice %q, want %q", again.notice, want)
	}

	third := openModel(t, m.ws, m.project, realDir(t))
	if len(undoLines(t, m.ws)) != 1 || strings.Contains(third.notice, "deleted with d") {
		t.Errorf("a third start: %d copies, notice %q; want nothing more", len(undoLines(t, m.ws)), third.notice)
	}
}

func TestEveryListedProjectIsTidiedAtTheStartAndTheNoticeCountsThem(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	a, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	b, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	ida := saveDeletedRecord(t, ws, a, "one", nil)
	idb1 := saveDeletedRecord(t, ws, b, "two", nil)
	idb2 := saveDeletedRecord(t, ws, b, "three", nil)

	m := openModel(t, ws, a, realDir(t))

	for _, c := range []struct {
		p  workspace.Project
		id string
	}{{a, ida}, {b, idb1}, {b, idb2}} {
		if recordOnDisk(t, ws, c.p, c.id) != nil || !undoHolds(t, ws, c.p, c.id) {
			t.Errorf("record %s of %s: still saved %v, copied %v", c.id, c.p.ID, recordOnDisk(t, ws, c.p, c.id) != nil, undoHolds(t, ws, c.p, c.id))
		}
	}
	if want := "Removed the leftover records of 3 agents deleted with d; a copy of each is in " + tracking.RemovedRecordsFile + " in Arbor's home"; m.notice != want {
		t.Errorf("notice %q, want %q", m.notice, want)
	}
}

func TestAStartWithNothingToRemoveSaysNothingAndKeepsWhatStays(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	p, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	worktree := saveDeletedRecord(t, ws, p, "kept-work", func(n *tree.Node) {
		n.WorktreePath, n.WorktreeBranch = t.TempDir(), "arbor/kept-work"
	})
	ended := saveDeletedRecord(t, ws, p, "just-ended", func(n *tree.Node) { n.EndedByYou, n.ResumeID = false, "conv-ended" })
	before, err := os.ReadFile(ws.SessionPath(p.ID))
	if err != nil {
		t.Fatal(err)
	}

	m := openModel(t, ws, p, realDir(t))

	if strings.Contains(m.notice, "deleted with d") {
		t.Errorf("notice %q with nothing removed", m.notice)
	}
	for _, id := range []string{worktree, ended} {
		if recordOnDisk(t, ws, p, id) == nil {
			t.Errorf("record %s was removed", id)
		}
	}
	if after, _ := os.ReadFile(ws.SessionPath(p.ID)); string(after) != string(before) {
		t.Error("the session file changed")
	}
	if lines := undoLines(t, ws); len(lines) != 0 {
		t.Errorf("%d lines in the undo file, want none", len(lines))
	}
}

func TestAProjectAnotherWindowHoldsIsLeftForTheNextStart(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	p, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	id := saveDeletedRecord(t, ws, p, "held", nil)
	lock, err := ws.LockProject(p.ID, 0)
	if err != nil {
		t.Fatal(err)
	}

	m := openModel(t, ws, p, realDir(t))

	if recordOnDisk(t, ws, p, id) == nil || len(undoLines(t, ws)) != 0 || strings.Contains(m.notice, "deleted with d") {
		t.Errorf("while another window holds the project: record there %v, %d copies, notice %q", recordOnDisk(t, ws, p, id) != nil, len(undoLines(t, ws)), m.notice)
	}
	lock.Release()
	openModel(t, ws, p, realDir(t))
	if recordOnDisk(t, ws, p, id) != nil || len(undoLines(t, ws)) != 1 {
		t.Errorf("the next start: record there %v, %d copies", recordOnDisk(t, ws, p, id) != nil, len(undoLines(t, ws)))
	}
}

func TestAWindowOpenBeforeTheTidyNeverSavesTheRecordBack(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	p, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	held, err := ws.LockProject(p.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	id := saveDeletedRecord(t, ws, p, "gone", nil)
	first := openModel(t, ws, p, realDir(t))
	held.Release()
	if first.tree.Get(id) == nil {
		t.Fatal("the first window does not hold the record")
	}

	openModel(t, ws, p, realDir(t))
	if recordOnDisk(t, ws, p, id) != nil {
		t.Fatal("the second start left the record")
	}
	if _, err := first.tree.AddAgentNode(tree.RootID, "new-one", tree.NodeAgent, ""); err != nil {
		t.Fatal(err)
	}
	first.persist()

	if recordOnDisk(t, ws, p, id) != nil {
		t.Error("the first window saved the removed record back")
	}
	if lines := undoLines(t, ws); len(lines) != 1 {
		t.Errorf("%d copies, want 1", len(lines))
	}
}

func putBack(t *testing.T, ws *workspace.Workspace, p workspace.Project, record json.RawMessage, change func(map[string]any)) {
	t.Helper()
	var r map[string]any
	if err := json.Unmarshal(record, &r); err != nil {
		t.Fatal(err)
	}
	change(r)
	data, err := os.ReadFile(ws.SessionPath(p.ID))
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	nodes := file["nodes"].(map[string]any)
	id, parent := r["id"].(string), r["parent_id"].(string)
	nodes[id] = r
	under := nodes[parent].(map[string]any)
	under["children_ids"] = append(under["children_ids"].([]any), id)
	out, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.SessionPath(p.ID), out, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestARecordPutBackFromTheUndoFileStaysOnlyWithoutItsEndedByYouMark(t *testing.T) {
	for name, c := range map[string]struct {
		change func(map[string]any)
		stays  bool
	}{
		"as it was copied":            {func(map[string]any) {}, false},
		"with ended_by_you taken out": {func(r map[string]any) { delete(r, "ended_by_you") }, true},
	} {
		t.Run(name, func(t *testing.T) {
			ws := workspace.Open(t.TempDir())
			p, err := ws.AddProject(realDir(t))
			if err != nil {
				t.Fatal(err)
			}
			id := saveDeletedRecord(t, ws, p, "undone", nil)
			openModel(t, ws, p, realDir(t))
			lines := undoLines(t, ws)
			if len(lines) != 1 || recordOnDisk(t, ws, p, id) != nil {
				t.Fatalf("the first start: %d copies, record there %v", len(lines), recordOnDisk(t, ws, p, id) != nil)
			}
			putBack(t, ws, p, lines[0].Record, c.change)
			if recordOnDisk(t, ws, p, id) == nil {
				t.Fatal("the record was not put back")
			}

			m := openModel(t, ws, p, realDir(t))

			if got := recordOnDisk(t, ws, p, id) != nil; got != c.stays {
				t.Errorf("record there after the next start: %v, want %v (notice %q)", got, c.stays, m.notice)
			}
			if c.stays && (m.tree.Get(id) == nil || strings.Contains(m.notice, "deleted with d")) {
				t.Errorf("in the tree %v, notice %q; want it kept and nothing said", m.tree.Get(id) != nil, m.notice)
			}
		})
	}
}
