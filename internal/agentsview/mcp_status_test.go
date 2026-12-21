package agentsview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/mcprun"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const statusList = `{"version": 1, "servers": {
  "fs": {"all": true, "server": {"command": "/bin/echo"}},
  "gh": {"all": true, "server": {"type": "http", "url": "https://example.invalid/mcp"}},
  "tok": {"all": true, "server": {"type": "http", "url": "https://example.invalid/t", "headers": {"Authorization": "Bearer ${TOK}"}}},
  "odd": {"all": true, "server": {"type": "http", "url": "https://example.invalid/o", "headers": {"X-Key": "written-out"}}}}}`

type statusRig struct {
	s     *State
	h     *fakeHost
	ws    *workspace.Workspace
	print string
}

func newStatusRig(t *testing.T) *statusRig {
	t.Helper()
	s, h, alpha, _ := newState(t)
	t.Cleanup(func() { s.mcpOld.signIn.saves.Wait() })
	was, wasManaged := tmuxdesk.MCPConfigFor, workspace.ManagedMCPPaths
	t.Cleanup(func() { tmuxdesk.MCPConfigFor, workspace.ManagedMCPPaths = was, wasManaged })
	tmuxdesk.MCPConfigFor = func(string, string) string { return "" }
	workspace.ManagedMCPPaths = []string{filepath.Join(t.TempDir(), "managed-mcp.json")}
	ws := h.ws
	if err := os.WriteFile(ws.MCPPath(), []byte(statusList), 0o600); err != nil {
		t.Fatal(err)
	}
	path, _, err := ws.MCPConfigFileFor(alpha.ID)
	if err != nil || path == "" {
		t.Fatalf("no list file: %q %v", path, err)
	}
	print := tmuxdesk.MCPPrintOfPath(path)
	s.agents.CodexPanes = []CodexPane{{Name: "cx1", State: CodexIdle, Path: alpha.Path, PaneID: "%1", ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Created: time.Now()}}
	s.agents.OpenCodePanes = []CodexPane{{Name: "oc1", State: CodexIdle, Path: alpha.Path, PaneID: "%2", Runtime: "opencode", ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Created: time.Now()}}
	s.agents.Polled = true
	return &statusRig{s: s, h: h, ws: ws, print: print}
}

func (r *statusRig) row(t *testing.T, name string) Row {
	t.Helper()
	for _, row := range r.s.AgentRows() {
		if row.TmuxName == name {
			return row
		}
	}
	t.Fatalf("no row in tmux session %s", name)
	return Row{}
}

func (r *statusRig) writeRuns(t *testing.T, recs ...mcprun.Record) {
	t.Helper()
	doc := struct {
		Version int                      `json:"version"`
		Records map[string]mcprun.Record `json:"records"`
	}{1, map[string]mcprun.Record{}}
	for _, rec := range recs {
		rec.At = time.Now()
		doc.Records[rec.Fingerprint+":"+rec.Name] = rec
	}
	data, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(r.ws.Home(), "mcp-run.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *statusRig) look(t *testing.T, panes map[string]paneMCP) {
	t.Helper()
	r.s.mcpOld.look = lookMCPNow(r.ws, nil, tmuxResult{PaneMCP: panes})
}

func has(lines []string, want string) bool {
	for _, l := range lines {
		if strings.Contains(l, want) {
			return true
		}
	}
	return false
}

func TestPaneMCPOfKeepsOneRecordPerSessionByLowerPane(t *testing.T) {
	owners := map[int]tmuxdesk.PaneOwner{
		10: {Session: "a", PaneID: "%12", MCP: tmuxdesk.MCPRecord{Print: "1111111111111111"}, StartPath: "/x"},
		11: {Session: "a", PaneID: "%9", MCP: tmuxdesk.MCPRecord{Print: "2222222222222222"}, StartPath: "/y"},
		12: {Session: "b", PaneID: "%3"},
		13: {Session: "", PaneID: "%4", MCP: tmuxdesk.MCPRecord{Print: "3333333333333333"}},
	}
	got := paneMCPOf(owners)
	if len(got) != 1 || got["a"].Rec.Print != "2222222222222222" || got["a"].Dir != "/y" {
		t.Fatalf("records %+v", got)
	}
}

func TestCodexAndOpenCodeAgentsGetTheOldListMarkAndARestartRow(t *testing.T) {
	r := newStatusRig(t)
	alpha := r.h.project
	old := "aaaaaaaaaaaaaaaa"
	r.look(t, map[string]paneMCP{"cx1": {Rec: tmuxdesk.MCPRecord{Print: old, Project: alpha.ID}}, "oc1": {Rec: tmuxdesk.MCPRecord{Print: r.print, Project: alpha.ID}}})
	if got := r.s.mcpOld.look.Now[mcpPaneKey("cx1")]; got != r.print {
		t.Fatalf("what cx1 would get now: %q, want %q", got, r.print)
	}
	cx, oc := r.row(t, "cx1"), r.row(t, "oc1")
	if !r.s.MCPOutOfDate(cx) || r.s.MCPOutOfDate(oc) {
		t.Fatalf("marks: cx1 %v, oc1 %v", r.s.MCPOutOfDate(cx), r.s.MCPOutOfDate(oc))
	}
	olds := r.s.MCPOldAgents()
	if len(olds) != 1 || olds[0].Name != "cx1" || olds[0].Label != "Codex" {
		t.Fatalf("old agents %+v", olds)
	}
	if got := MCPOldWords(olds); got != "1 running agent keeps the old list of MCP servers until it is restarted: cx1" {
		t.Fatalf("words %q", got)
	}
	r.s.mcpOld.look.Recorded[mcpPaneKey("oc1")] = tmuxdesk.MCPRecord{Print: old}
	if len(r.s.MCPOldAgents()) != 2 || !r.s.MCPOutOfDate(r.row(t, "oc1")) {
		t.Fatal("an OpenCode agent with another list was not marked")
	}
	cx.Worker = true
	if r.s.MCPOutOfDate(cx) {
		t.Fatal("a crew worker was marked")
	}
}

func TestLookMCPNowReadsEachListAndTheLaunchersRecordsOnce(t *testing.T) {
	r := newStatusRig(t)
	r.writeRuns(t, mcprun.Record{Fingerprint: r.print, Name: "fs", State: mcprun.StateStart})
	r.look(t, map[string]paneMCP{"cx1": {Rec: tmuxdesk.MCPRecord{Print: r.print, Project: r.h.project.ID}}, "x": {Rec: tmuxdesk.MCPRecord{Print: tmuxdesk.MCPNone}}})
	info, ok := r.s.mcpOld.look.Lists[r.print]
	if !ok || len(info.Servers) != 4 {
		t.Fatalf("list %+v %v", info, ok)
	}
	if _, ok := r.s.mcpOld.look.Lists[tmuxdesk.MCPNone]; ok {
		t.Fatal("read a list for the fingerprint none")
	}
	if rec := r.s.mcpOld.look.Runs[[2]string{r.print, "fs"}]; rec.State != mcprun.StateStart {
		t.Fatalf("launcher record %+v", rec)
	}
	want := map[string]bool{"gh": true, "odd": true}
	for _, sv := range info.Servers {
		if sv.SignIn != want[sv.Name] {
			t.Errorf("%s may need a sign-in: %v", sv.Name, sv.SignIn)
		}
	}
	if info.Skipped[workspace.MCPCodex]["odd"] == "" {
		t.Errorf("Codex was not said to be refused the written-out header: %+v", info.Skipped)
	}
}

func TestMCPLinesSayWhatBecameOfEachServer(t *testing.T) {
	r := newStatusRig(t)
	p := r.print
	r.writeRuns(t,
		mcprun.Record{Fingerprint: p, Name: "fs", State: mcprun.StateExit, Code: 7},
		mcprun.Record{Fingerprint: "serve", Name: "cx1", State: mcprun.StateStart},
	)
	r.look(t, map[string]paneMCP{
		"cx1": {Rec: tmuxdesk.MCPRecord{Print: p, Project: r.h.project.ID}, Tools: "1"},
		"oc1": {Rec: tmuxdesk.MCPRecord{Print: p, Project: r.h.project.ID}, Tools: "1"},
	})
	cx := r.s.MCPLinesOf(r.row(t, "cx1"))
	for _, want := range []string{"MCP servers handed", "fs: exited 7", "gh: handed (remote, no status; may need a sign-in)", "tok: handed (remote, no status)", "odd: not handed: ", "arbor tools: connected"} {
		if !has(cx, want) {
			t.Errorf("the Codex agent's lines lack %q:\n%s", want, strings.Join(cx, "\n"))
		}
	}
	oc := r.s.MCPLinesOf(r.row(t, "oc1"))
	if !has(oc, "fs: exited 7") || !has(oc, "arbor tools: handed, not connected yet") {
		t.Errorf("the OpenCode agent's lines:\n%s", strings.Join(oc, "\n"))
	}
	for _, c := range []struct {
		rec  mcprun.Record
		want string
	}{
		{mcprun.Record{State: mcprun.StateStart}, "fs: started"},
		{mcprun.Record{State: mcprun.StateNotFound, Detail: "no such file"}, "fs: not found: no such file"},
		{mcprun.Record{State: mcprun.StateRefused, Detail: "TOK is not set"}, "fs: refused: TOK is not set"},
		{mcprun.Record{State: mcprun.StateFailed, Detail: "denied"}, "fs: could not start: denied"},
	} {
		c.rec.Fingerprint, c.rec.Name = p, "fs"
		r.writeRuns(t, c.rec)
		r.look(t, map[string]paneMCP{"cx1": {Rec: tmuxdesk.MCPRecord{Print: p, Project: r.h.project.ID}}})
		if got := r.s.MCPLinesOf(r.row(t, "cx1")); !has(got, c.want) {
			t.Errorf("want %q in:\n%s", c.want, strings.Join(got, "\n"))
		}
	}
	if err := os.Remove(filepath.Join(r.ws.Home(), "mcp-run.json")); err != nil {
		t.Fatal(err)
	}
	r.look(t, map[string]paneMCP{"cx1": {Rec: tmuxdesk.MCPRecord{Print: p, Project: r.h.project.ID}}})
	if got := r.s.MCPLinesOf(r.row(t, "cx1")); !has(got, "fs: handed, not started yet") || has(got, "arbor tools: connected") {
		t.Errorf("with no launcher record:\n%s", strings.Join(got, "\n"))
	}
}

func TestMCPLinesMarkAnOldListAndHandleNoRecordOrNoServers(t *testing.T) {
	r := newStatusRig(t)
	r.look(t, map[string]paneMCP{"cx1": {Rec: tmuxdesk.MCPRecord{Print: "aaaaaaaaaaaaaaaa", Project: r.h.project.ID}}, "oc1": {Rec: tmuxdesk.MCPRecord{Print: tmuxdesk.MCPNone}}})
	if got := r.s.MCPLinesOf(r.row(t, "cx1")); !has(got, "MCP servers: none handed (old list: restart to get the current one)") {
		t.Errorf("an old list that could not be read:\n%s", strings.Join(got, "\n"))
	}
	if got := r.s.MCPLinesOf(r.row(t, "oc1")); !has(got, "MCP servers: none handed (old list") {
		t.Errorf("none handed, and the list has servers now:\n%s", strings.Join(got, "\n"))
	}
	if err := os.WriteFile(r.ws.MCPPath(), []byte(`{"version": 1, "servers": {}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.look(t, map[string]paneMCP{"oc1": {Rec: tmuxdesk.MCPRecord{Print: tmuxdesk.MCPNone}}})
	if got := r.s.MCPLinesOf(r.row(t, "oc1")); !has(got, "MCP servers: none handed") || has(got, "old list") {
		t.Errorf("none handed and none to hand:\n%s", strings.Join(got, "\n"))
	}
	r.look(t, nil)
	if got := r.s.MCPLinesOf(r.row(t, "cx1")); got != nil {
		t.Errorf("an agent started before records were kept has lines: %v", got)
	}
}

func TestMCPLinesForClaudeAreHandedWithNoLauncherStatus(t *testing.T) {
	r := newStatusRig(t)
	place(r.s, map[string]workspace.Project{"a1": r.h.project}, session("a1", claudecode.StateIdle))
	r.s.agents.MCPPrints = map[string]mcpRecord{"a1": {Print: r.print, Project: r.h.project.ID}}
	r.s.mcpOld.look = lookMCPNow(r.ws, nil, tmuxResult{MCP: r.s.agents.MCPPrints})
	got := r.s.MCPLinesOf(rowOf(t, r.s, "a1"))
	if !has(got, "fs: handed (Claude Code starts it itself, no status)") || !has(got, "gh: handed (remote, no status; may need a sign-in)") || has(got, "not handed") {
		t.Errorf("Claude's lines:\n%s", strings.Join(got, "\n"))
	}
}

func TestGrokAndAntigravityKeepTheirOwnMCPList(t *testing.T) {
	r := newStatusRig(t)
	for _, runtime := range []string{"grok", "agy"} {
		got := r.s.MCPLinesOf(Row{Runtime: runtime, TmuxName: "g"})
		if len(got) != 1 || got[0] != MCPKeepsOwnLine || !strings.Contains(got[0], "Keeps its own MCP list") {
			t.Errorf("%s: %v", runtime, got)
		}
	}
	if got := r.s.MCPLinesOf(Row{Runtime: "grok", Remote: &RemoteRef{}}); got != nil {
		t.Errorf("another computer's row: %v", got)
	}
}
