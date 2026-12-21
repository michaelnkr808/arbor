package agentsview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/mcprun"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func (r *statusRig) writeRunsAt(t *testing.T, at time.Time, recs ...mcprun.Record) {
	t.Helper()
	doc := struct {
		Version int                      `json:"version"`
		Records map[string]mcprun.Record `json:"records"`
	}{1, map[string]mcprun.Record{}}
	for _, rec := range recs {
		rec.At = at
		doc.Records[rec.Fingerprint+":"+rec.Name] = rec
	}
	data, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(r.ws.Home(), "mcp-run.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestArborToolsShowConnectedOnlyForAServeRecordOfThisAgentsOwnRun(t *testing.T) {
	r := newStatusRig(t)
	p := r.print
	began := time.Now().Add(-10 * time.Minute)
	r.s.agents.CodexPanes[0].Created = began
	panes := map[string]paneMCP{"cx1": {Rec: tmuxdesk.MCPRecord{Print: p, Project: r.h.project.ID}, Tools: "1"}}

	r.writeRunsAt(t, began.Add(-time.Hour), mcprun.Record{Fingerprint: mcprun.ServeKey, Name: "cx1", State: mcprun.StateStart})
	r.look(t, panes)
	if got := r.s.MCPLinesOf(r.row(t, "cx1")); has(got, "arbor tools: connected") || !has(got, "arbor tools: handed, not connected yet") {
		t.Errorf("a serve record from before the agent began:\n%s", strings.Join(got, "\n"))
	}

	r.writeRunsAt(t, began.Add(time.Minute), mcprun.Record{Fingerprint: mcprun.ServeKey, Name: "cx1", State: mcprun.StateStart})
	r.look(t, panes)
	if got := r.s.MCPLinesOf(r.row(t, "cx1")); !has(got, "arbor tools: connected") {
		t.Errorf("a serve record from the agent's own run:\n%s", strings.Join(got, "\n"))
	}

	r.writeRunsAt(t, began.Add(time.Minute), mcprun.Record{Fingerprint: mcprun.ServeKey, Name: "oc1", State: mcprun.StateStart})
	r.look(t, panes)
	if got := r.s.MCPLinesOf(r.row(t, "cx1")); has(got, "arbor tools: connected") {
		t.Errorf("another agent's serve record:\n%s", strings.Join(got, "\n"))
	}
}

func TestALauncherRecordOlderThanTheAgentDoesNotShowOnIt(t *testing.T) {
	r := newStatusRig(t)
	p := r.print
	began := time.Now().Add(-10 * time.Minute)
	r.s.agents.CodexPanes[0].Created = began
	panes := map[string]paneMCP{"cx1": {Rec: tmuxdesk.MCPRecord{Print: p, Project: r.h.project.ID}}}

	r.writeRunsAt(t, began.Add(-time.Hour), mcprun.Record{Fingerprint: p, Name: "fs", State: mcprun.StateExit, Code: 7})
	r.look(t, panes)
	if got := r.s.MCPLinesOf(r.row(t, "cx1")); has(got, "fs: exited 7") || !has(got, "fs: handed, not started yet") {
		t.Errorf("an exit from before the agent began:\n%s", strings.Join(got, "\n"))
	}

	r.writeRunsAt(t, began.Add(time.Minute), mcprun.Record{Fingerprint: p, Name: "fs", State: mcprun.StateExit, Code: 7})
	r.look(t, panes)
	if got := r.s.MCPLinesOf(r.row(t, "cx1")); !has(got, "fs: exited 7") {
		t.Errorf("an exit after the agent began:\n%s", strings.Join(got, "\n"))
	}

	r.s.agents.CodexPanes[0].Created = began.Add(time.Hour)
	r.look(t, panes)
	if got := r.s.MCPLinesOf(r.row(t, "cx1")); has(got, "fs: exited 7") {
		t.Errorf("an exit from before a restart:\n%s", strings.Join(got, "\n"))
	}
}

func TestArborToolsLineFollowsWhatTheAgentGotAtItsStart(t *testing.T) {
	r := newStatusRig(t)
	line := func(tools string) []string {
		r.look(t, map[string]paneMCP{"cx1": {Rec: tmuxdesk.MCPRecord{Print: r.print, Project: r.h.project.ID}, Tools: tools}})
		return r.s.MCPLinesOf(r.row(t, "cx1"))
	}
	setting := func(off bool) {
		doc := "{}"
		if off {
			doc = `{"arbor_tools_off": true}`
		}
		if err := os.WriteFile(filepath.Join(r.ws.Home(), "settings.json"), []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	setting(true)
	if got := line("1"); !has(got, "arbor tools: handed, not connected yet") {
		t.Errorf("handed at the start, setting off now:\n%s", strings.Join(got, "\n"))
	}
	setting(false)
	if got := line("0"); has(got, "arbor tools") {
		t.Errorf("not handed at the start, setting on now:\n%s", strings.Join(got, "\n"))
	}
	if got := line(""); has(got, "arbor tools") {
		t.Errorf("an agent that kept no record of it:\n%s", strings.Join(got, "\n"))
	}
}

func TestAHandEditedSettingsFileDoesNotChangeTheToolsLine(t *testing.T) {
	r := newStatusRig(t)
	panes := map[string]paneMCP{"cx1": {Rec: tmuxdesk.MCPRecord{Print: r.print, Project: r.h.project.ID}, Tools: "0"}}
	for _, doc := range []string{`{"arbor_tools_off": false}`, `{"arbor_tools_off": true}`, `not json`} {
		if err := os.WriteFile(filepath.Join(r.ws.Home(), "settings.json"), []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		r.look(t, panes)
		if got := r.s.MCPLinesOf(r.row(t, "cx1")); has(got, "arbor tools") {
			t.Errorf("settings %s showed a tools line for an agent that was not handed them:\n%s", doc, strings.Join(got, "\n"))
		}
	}
}

func TestCouldNotStartIsSaidOnce(t *testing.T) {
	r := newStatusRig(t)
	panes := map[string]paneMCP{"cx1": {Rec: tmuxdesk.MCPRecord{Print: r.print, Project: r.h.project.ID}}}
	r.writeRuns(t, mcprun.Record{Fingerprint: r.print, Name: "fs", State: mcprun.StateFailed, Detail: "could not start: fork/exec /bin/echo: permission denied"})
	r.look(t, panes)
	got := r.s.MCPLinesOf(r.row(t, "cx1"))
	if !has(got, "fs: could not start: fork/exec /bin/echo: permission denied") || has(got, "could not start: could not start") {
		t.Errorf("lines:\n%s", strings.Join(got, "\n"))
	}
}

func TestThePanesToolsRecordReachesTheLookByTheSameKeyAsItsList(t *testing.T) {
	owners := map[int]tmuxdesk.PaneOwner{
		10: {Session: "cx1", PaneID: "%1", MCP: tmuxdesk.MCPRecord{Print: "1111111111111111"}, MCPTools: "1"},
		11: {Session: "cx2", PaneID: "%2", MCP: tmuxdesk.MCPRecord{Print: "1111111111111111"}, MCPTools: "0"},
		12: {Session: "cx3", PaneID: "%3", MCP: tmuxdesk.MCPRecord{Print: "1111111111111111"}},
	}
	r := newStatusRig(t)
	look := lookMCPNow(r.ws, nil, tmuxResult{PaneMCP: paneMCPOf(owners), MCPTools: map[string]string{"ag1": "1"}})
	want := map[string]string{mcpPaneKey("cx1"): "1", mcpPaneKey("cx2"): "0", "ag1": "1"}
	if len(look.Tools) != len(want) {
		t.Fatalf("tools by key: %v", look.Tools)
	}
	for k, v := range want {
		if look.Tools[k] != v {
			t.Errorf("%s: %q, want %q", k, look.Tools[k], v)
		}
	}
}
