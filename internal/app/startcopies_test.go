package app

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func ghostRecord(id, name, conv, pane string, pid int, at int64) map[string]any {
	start := "S" + name
	return map[string]any{
		"id": id, "parent_id": "1", "title": name, "type": "agent_link", "status": "idle",
		"claude_id": "term-" + conv, "claude_name": name, "agent_runtime": "claude", "kept": true,
		"resume_id": conv, "claude_cwd": "/p", "stopped_by_restart": true, "children_ids": []string{},
		"tmux_session": name, "tmux_pane": pane, "tmux_pid": pid, "proc_server": "srv",
		"pane_start": start, "agent_pid": pid, "agent_start": start, "proc_at": at, "claude_start": start,
	}
}

func writeGhostSession(t *testing.T, ws *workspace.Workspace, p workspace.Project, copies int) {
	t.Helper()
	nodes := map[string]any{}
	kids := []string{}
	add := func(id string, n map[string]any) {
		nodes[id] = n
		kids = append(kids, id)
	}
	add("1.1", ghostRecord("1.1", "cplain", "conv-p", "%2", 800, 1796930300000))
	for i := 0; i < copies; i++ {
		id := "1." + string(rune('2'+i))
		add(id, ghostRecord(id, "cwrap", "conv-w", "%1", 900, 1796930301000+int64(i)*2000))
	}
	nodes["1"] = map[string]any{"id": "1", "parent_id": "", "title": "Root", "type": "root", "status": "idle", "children_ids": kids}
	data, err := json.MarshalIndent(map[string]any{"root_id": "1", "active_node_id": "1", "nodes": nodes}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(ws.SessionPath(p.ID)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.SessionPath(p.ID), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func restartRows(nodes map[string]*tree.Node, name string) []string {
	var out []string
	for id, n := range nodes {
		if n.AwaitsRestore() && n.Process.TmuxSession == name {
			out = append(out, id)
		}
	}
	return out
}

func removedLines(t *testing.T, ws *workspace.Workspace) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(ws.Home(), tracking.RemovedRecordsFile))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func TestArborsStartCleansTheCopiesTheOldBuildReallyWrote(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	a, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	b, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p    workspace.Project
		name string
	}{{a, "wrapped-start-copies-a.json"}, {b, "wrapped-start-copies-b.json"}} {
		p, name := c.p, c.name
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(ws.SessionPath(p.ID)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ws.SessionPath(p.ID), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := map[string]map[string]string{a.ID: savedNodes(t, ws.SessionPath(a.ID)), b.ID: savedNodes(t, ws.SessionPath(b.ID))}
	st, err := tree.Load(ws.SessionPath(a.ID))
	if err != nil {
		t.Fatal(err)
	}
	gw := restartRows(st.Nodes, "gw")
	newest, killed := "", 0
	for _, id := range gw {
		if newest == "" || st.Nodes[id].Process.ProcAt > st.Nodes[newest].Process.ProcAt {
			newest = id
		}
	}
	for _, n := range st.Nodes {
		if n.Process.TmuxSession == "gw" && n.Status == tree.StatusKilled {
			killed++
		}
	}
	if len(gw) != 21 || killed != 94 {
		t.Fatalf("the saved home holds %d gw restart rows and %d ended gw records, want 21 and 94", len(gw), killed)
	}

	openModel(t, ws, a, realDir(t))

	after := savedNodes(t, ws.SessionPath(a.ID))
	if got := restartRows(loadNodes(t, ws.SessionPath(a.ID)), "gw"); len(got) != 1 || got[0] != newest {
		t.Errorf("gw restart rows after the start: %v, want only the newest, %s", got, newest)
	}
	for id, was := range before[a.ID] {
		if id == "1" {
			continue
		}
		removed := slices.Contains(gw, id) && id != newest
		switch now, ok := after[id]; {
		case removed && ok:
			t.Errorf("copy %s is still saved", id)
		case !removed && !ok:
			t.Errorf("record %s is gone, want it left", id)
		case !removed && now != was:
			t.Errorf("record %s changed:\n%s\nwas\n%s", id, now, was)
		}
	}
	if !maps.Equal(savedNodes(t, ws.SessionPath(b.ID)), before[b.ID]) {
		t.Error("the other project's records changed")
	}
	if lines := removedLines(t, ws); len(lines) != 20 {
		t.Errorf("%d removed records kept in %s, want 20", len(lines), tracking.RemovedRecordsFile)
	}

	openModel(t, ws, a, realDir(t))
	if lines := removedLines(t, ws); len(lines) != 20 || !maps.Equal(savedNodes(t, ws.SessionPath(a.ID)), after) {
		t.Errorf("a second start changed something: %d lines kept", len(lines))
	}
}

func savedNodes(t *testing.T, path string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for id, n := range loadNodes(t, path) {
		data, err := json.Marshal(n)
		if err != nil {
			t.Fatal(err)
		}
		out[id] = string(data)
	}
	return out
}

func loadNodes(t *testing.T, path string) map[string]*tree.Node {
	t.Helper()
	st, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return st.Nodes
}

func TestCopiesStayWhenTheirRemovalCantBeSavedAndAreKeptOnceWhenItCan(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	a, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	writeGhostSession(t, ws, a, 4)
	dir := filepath.Dir(ws.SessionPath(a.ID))
	lock, err := ws.LockProject(a.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	lock.Release()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	m := openModel(t, ws, a, realDir(t))

	if got := restartRows(m.tree.State().Nodes, "cwrap"); len(got) != 4 {
		t.Errorf("on screen after a failed save: %v, want the four records the file still holds", got)
	}
	if lines := removedLines(t, ws); len(lines) != 3 {
		t.Fatalf("%d records kept, want 3", len(lines))
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	again := openModel(t, ws, a, realDir(t))
	if got := restartRows(again.tree.State().Nodes, "cwrap"); len(got) != 1 {
		t.Errorf("after the next start: %v, want one", got)
	}
	if lines := removedLines(t, ws); len(lines) != 3 {
		t.Errorf("%d records kept after the next start, want each copy once (3)", len(lines))
	}
}

func TestArborsStartLeavesOneRecordOfAnAgentTheWrappedStartBugCopied(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	a, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	b, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	writeGhostSession(t, ws, a, 6)
	writeGhostSession(t, ws, b, 3)

	m := openModel(t, ws, a, realDir(t))

	for _, c := range []struct {
		p      workspace.Project
		newest string
	}{{a, "1.7"}, {b, "1.4"}} {
		st, err := tree.Load(ws.SessionPath(c.p.ID))
		if err != nil {
			t.Fatal(err)
		}
		for where, nodes := range map[string]map[string]*tree.Node{"on screen": m.stores[c.p.ID].tree.State().Nodes, "on disk": st.Nodes} {
			if got := restartRows(nodes, "cwrap"); len(got) != 1 || got[0] != c.newest {
				t.Errorf("%s %s: cwrap restart rows %v, want only the newest, %s", c.p.ID[:3], where, got, c.newest)
			}
			if got := restartRows(nodes, "cplain"); len(got) != 1 {
				t.Errorf("%s %s: cplain restart rows %v, want its one record", c.p.ID[:3], where, got)
			}
		}
	}
	if lines := removedLines(t, ws); len(lines) != 5+2 {
		t.Errorf("%d removed records kept in %s, want 7", len(lines), tracking.RemovedRecordsFile)
	}
	logs, _ := filepath.Glob(filepath.Join(ws.Home(), "log", "*.md"))
	var day string
	for _, f := range logs {
		data, _ := os.ReadFile(f)
		day += string(data)
	}
	if n := strings.Count(day, "conversation conv-w"); n != 7 {
		t.Errorf("the daily log names %d removed records, want 7:\n%s", n, day)
	}

	again := openModel(t, ws, a, realDir(t))
	if lines := removedLines(t, ws); len(lines) != 7 {
		t.Errorf("a second start removed more: %d records kept, want 7", len(lines))
	}
	if got := restartRows(again.stores[b.ID].tree.State().Nodes, "cwrap"); len(got) != 1 {
		t.Errorf("after a second start: %v, want one", got)
	}
}
