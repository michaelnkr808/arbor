package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Agents that keep an old list of Arbor's MCP servers (mcp_old.go).

// oldState is the Agents view with two running Claude agents of alpha, a1
// and a2, and Arbor handing out its servers.
func oldState(t *testing.T) (*State, *fakeHost, workspace.Project) {
	t.Helper()
	s, h, alpha, _ := newState(t)
	was := tmuxdesk.MCPConfigFor
	t.Cleanup(func() { tmuxdesk.MCPConfigFor = was })
	tmuxdesk.MCPConfigFor = func(string, string) string { return "" }
	place(s, map[string]workspace.Project{"a1": alpha, "a2": alpha}, session("a1", claudecode.StateIdle), session("a2", claudecode.StateIdle))
	return s, h, alpha
}

func rowOf(t *testing.T, s *State, id string) Row {
	t.Helper()
	for _, r := range s.AgentRows() {
		if r.Session != nil && r.Session.ID == id {
			return r
		}
	}
	t.Fatalf("no row for %s", id)
	return Row{}
}

func oldNames(s *State) string {
	var names []string
	for _, a := range s.MCPOldAgents() {
		names = append(names, a.Name)
	}
	return strings.Join(names, ",")
}

// An agent is out of date only when its recorded list and the one it would
// get now are both known and differ. One with no record (started before
// Arbor kept one) is unknown and never flagged.
func TestMCPOutOfDateNeedsBothPrintsAndADifference(t *testing.T) {
	s, _, _ := oldState(t)
	s.agents.MCPPrints = map[string]mcpRecord{"a1": {Print: "aaaaaaaaaaaaaaaa"}, "a2": {Print: "none"}}
	s.mcpOld.look.Now = map[string]string{"a1": "bbbbbbbbbbbbbbbb", "a2": "none"}
	if !s.MCPOutOfDate(rowOf(t, s, "a1")) || s.MCPOutOfDate(rowOf(t, s, "a2")) {
		t.Fatalf("a1 differs, a2 does not: %v %v", s.MCPOutOfDate(rowOf(t, s, "a1")), s.MCPOutOfDate(rowOf(t, s, "a2")))
	}
	if got := oldNames(s); got != "a1" {
		t.Fatalf("old agents %q", got)
	}
	delete(s.agents.MCPPrints, "a1") // unknown: no record
	if s.MCPOutOfDate(rowOf(t, s, "a1")) || oldNames(s) != "" {
		t.Fatal("an agent with no record was flagged")
	}
	s.agents.MCPPrints["a1"] = mcpRecord{Print: "aaaaaaaaaaaaaaaa"}
	delete(s.mcpOld.look.Now, "a1") // nothing worked out for it
	if s.MCPOutOfDate(rowOf(t, s, "a1")) {
		t.Fatal("an agent with no answer for now was flagged")
	}
}

// A Codex agent, a crew worker and another computer's agent are never
// flagged, whatever the records say.
func TestMCPOutOfDateNeverFlagsCodexWorkersOrRemotes(t *testing.T) {
	s, _, _ := oldState(t)
	s.agents.MCPPrints = map[string]mcpRecord{"a1": {Print: "aaaaaaaaaaaaaaaa"}}
	s.mcpOld.look.Now = map[string]string{"a1": "none"}
	r := rowOf(t, s, "a1")
	if !s.MCPOutOfDate(r) {
		t.Fatal("the plain row is not flagged")
	}
	codex, worker, remote := r, r, r
	codex.Runtime = runtimeCodex
	worker.Worker = true
	remote.Remote = &RemoteRef{}
	for name, row := range map[string]Row{"codex": codex, "worker": worker, "remote": remote} {
		if s.MCPOutOfDate(row) {
			t.Errorf("%s was flagged", name)
		}
	}
}

// The status bar says it once for each new set of agents; the same ones are
// not said again, and a new one is.
func TestTellMCPOldSaysEachNewSetOnce(t *testing.T) {
	s, h, _ := oldState(t)
	s.agents.MCPPrints = map[string]mcpRecord{"a1": {Print: "aaaaaaaaaaaaaaaa"}, "a2": {Print: "aaaaaaaaaaaaaaaa"}}
	s.mcpOld.look.Now = map[string]string{"a1": "none", "a2": "aaaaaaaaaaaaaaaa"}
	s.tellMCPOld()
	if want := "1 running Claude agent keeps the old list of MCP servers until it is restarted: a1 (:mcp offers to restart it)"; h.notice != want {
		t.Fatalf("notice %q", h.notice)
	}
	h.notice = ""
	s.tellMCPOld()
	if h.notice != "" {
		t.Fatalf("said again: %q", h.notice)
	}
	s.mcpOld.look.Now["a2"] = "none"
	s.tellMCPOld()
	if !strings.HasPrefix(h.notice, "2 running Claude agents keep the old list") || !strings.Contains(h.notice, "a1, a2") {
		t.Fatalf("a new one was not said: %q", h.notice)
	}
	// A screen that hands out nothing (arbor list) says nothing.
	tmuxdesk.MCPConfigFor = nil
	s.mcpOld.told, h.notice = nil, ""
	s.tellMCPOld()
	if h.notice != "" {
		t.Fatalf("said without the hook: %q", h.notice)
	}
}

// What an agent would get now is worked out for the project its start was
// made for, else its folder's, with the same fingerprint a start would name;
// RefreshMCPOld works it out again after a change.
func TestLookMCPNowUsesTheStartsProjectAndRefreshes(t *testing.T) {
	s, h, alpha := oldState(t)
	ws := h.ws
	was := workspace.ManagedMCPPaths
	t.Cleanup(func() { workspace.ManagedMCPPaths = was })
	workspace.ManagedMCPPaths = []string{filepath.Join(t.TempDir(), "managed-mcp.json")}
	list := `{"version": 1, "servers": {"a": {"projects": {"` + alpha.ID + `": true}, "server": {"command": "x"}}}}`
	if err := os.WriteFile(ws.MCPPath(), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	sessions := []claudecode.Session{{ID: "a1", Cwd: alpha.Path}, {ID: "a2", Cwd: t.TempDir()}, {ID: "a3", Cwd: t.TempDir()}}
	tm := tmuxResult{MCP: map[string]mcpRecord{"a1": {Print: "none"}, "a2": {Print: "none", Project: alpha.ID}, "a3": {Print: "none"}}}
	l := lookMCPNow(ws, sessions, tm)
	want := ws.MCPPrintFor(alpha.ID)
	if want == tmuxdesk.MCPNone || l.Now["a1"] != want || l.Now["a2"] != want || l.Now["a3"] != tmuxdesk.MCPNone {
		t.Fatalf("now %v, want %q for a1 (folder) and a2 (start's project), none for a3", l.Now, want)
	}
	if file, _, _ := ws.MCPConfigFileFor(alpha.ID); tmuxdesk.MCPPrintOfPath(file) != want {
		t.Fatalf("the print %q is not the handed file's %q", want, file)
	}
	s.agents.MCPPrints = map[string]mcpRecord{"a1": {Print: want}, "a2": {Print: want}}
	s.mcpOld.look = l
	if oldNames(s) != "" {
		t.Fatalf("nothing changed yet: %q", oldNames(s))
	}
	_ = os.WriteFile(ws.MCPPath(), []byte(`{"version": 1, "servers": {}}`), 0o600)
	var names []string
	for _, a := range s.RefreshMCPOld() {
		names = append(names, a.Name)
	}
	if strings.Join(names, ",") != "a1,a2" {
		t.Fatalf("after the change %q", names)
	}
}

// While the status bar still shows what tellMCPOld said, it follows the
// agents: fewer, it says so; none, it goes. Another notice that took its
// place is left alone.
func TestTellMCPOldNoticeFollowsTheAgentsAndGoes(t *testing.T) {
	s, h, _ := oldState(t)
	s.agents.MCPPrints = map[string]mcpRecord{"a1": {Print: "aaaaaaaaaaaaaaaa"}, "a2": {Print: "aaaaaaaaaaaaaaaa"}}
	s.mcpOld.look.Now = map[string]string{"a1": "none", "a2": "none"}
	s.tellMCPOld()
	if !strings.HasSuffix(h.notice, "a1, a2 (:mcp offers to restart them)") {
		t.Fatalf("notice %q", h.notice)
	}
	s.mcpOld.look.Now["a2"] = "aaaaaaaaaaaaaaaa" // a2 was restarted
	s.tellMCPOld()
	if !strings.HasSuffix(h.notice, ": a1 (:mcp offers to restart it)") {
		t.Fatalf("one left: %q", h.notice)
	}
	s.mcpOld.look.Now["a1"] = "aaaaaaaaaaaaaaaa"
	s.tellMCPOld()
	if h.notice != "" {
		t.Fatalf("none left, the notice stayed: %q", h.notice)
	}
	// Another notice in its place stays.
	s.mcpOld.look.Now["a1"] = "none"
	s.tellMCPOld()
	h.notice = "Started bk3"
	s.mcpOld.look.Now["a1"] = "aaaaaaaaaaaaaaaa"
	s.tellMCPOld()
	if h.notice != "Started bk3" {
		t.Fatalf("another notice was cleared: %q", h.notice)
	}
}

// A list that can't be read is unknown: nobody is flagged and nothing is
// said, even for agents with a record.
func TestARefusedListFlagsNobody(t *testing.T) {
	s, h, alpha := oldState(t)
	ws := h.ws
	was := workspace.ManagedMCPPaths
	t.Cleanup(func() { workspace.ManagedMCPPaths = was })
	workspace.ManagedMCPPaths = []string{filepath.Join(t.TempDir(), "managed-mcp.json")}
	if err := os.WriteFile(ws.MCPPath(), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	tm := tmuxResult{MCP: map[string]mcpRecord{"a1": {Print: "aaaaaaaaaaaaaaaa", Project: alpha.ID}, "a2": {Print: "none", Project: alpha.ID}}}
	s.agents.MCPPrints = tm.MCP
	s.takeMCPLook(lookMCPNow(ws, nil, tm), s.mcpOld.gen)
	s.tellMCPOld()
	if oldNames(s) != "" || h.notice != "" || s.MCPOutOfDate(rowOf(t, s, "a1")) {
		t.Fatalf("old %q notice %q", oldNames(s), h.notice)
	}
	if got := s.RefreshMCPOld(); len(got) != 0 {
		t.Fatalf("after a refresh: %v", got)
	}
}

// A poll that started before a look worked out on the MCP tab read the list
// before the change: its answer is worked out again, so the agents the tab
// just named stay named and are not said a second time.
func TestAStalePollDoesNotUndoTheTabsLook(t *testing.T) {
	s, h, alpha := oldState(t)
	ws := h.ws
	was := workspace.ManagedMCPPaths
	t.Cleanup(func() { workspace.ManagedMCPPaths = was })
	workspace.ManagedMCPPaths = []string{filepath.Join(t.TempDir(), "managed-mcp.json")}
	tm := tmuxResult{MCP: map[string]mcpRecord{"a1": {Print: "none", Project: alpha.ID}}}
	s.agents.MCPPrints = tm.MCP
	s.takeMCPLook(lookMCPNow(ws, nil, tm), s.mcpOld.gen)
	gen := s.mcpOld.gen
	stale := lookMCPNow(ws, nil, tm) // the poll reads the list: no servers, a1 is up to date
	list := `{"version": 1, "servers": {"a": {"all": true, "server": {"command": "x"}}}}`
	if err := os.WriteFile(ws.MCPPath(), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.RefreshMCPOld(); len(got) != 1 { // the tab's change: a1 is old now
		t.Fatalf("after the change %v", got)
	}
	s.takeMCPLook(stale, gen) // the poll lands
	s.tellMCPOld()
	if oldNames(s) != "a1" || h.notice != "" {
		t.Fatalf("the stale poll won: old %q notice %q", oldNames(s), h.notice)
	}
}

// A list that could not be read for a while names nobody; once it is mended,
// the agents the status bar named before are not named a second time.
func TestAMendedListDoesNotNameTheSameAgentsAgain(t *testing.T) {
	s, h, alpha := oldState(t)
	ws := h.ws
	was := workspace.ManagedMCPPaths
	t.Cleanup(func() { workspace.ManagedMCPPaths = was })
	workspace.ManagedMCPPaths = []string{filepath.Join(t.TempDir(), "managed-mcp.json")}
	tm := tmuxResult{MCP: map[string]mcpRecord{"a1": {Print: "none", Project: alpha.ID}}}
	s.agents.MCPPrints = tm.MCP
	poll := func() {
		s.takeMCPLook(lookMCPNow(ws, nil, tm), s.mcpOld.gen)
		s.tellMCPOld()
	}
	write := func(list string) {
		if err := os.WriteFile(ws.MCPPath(), []byte(list), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"version": 1, "servers": {"a": {"all": true, "server": {"command": "x"}}}}`)
	poll()
	if !strings.Contains(h.notice, "a1") {
		t.Fatalf("the change was not said: %q", h.notice)
	}
	h.notice = ""
	write("{broken") // a typo by hand
	poll()
	if oldNames(s) != "" || h.notice != "" {
		t.Fatalf("while broken: old %q notice %q", oldNames(s), h.notice)
	}
	if got := s.RefreshMCPOld(); len(got) != 0 {
		t.Fatalf("while broken, a refresh: %v", got)
	}
	write(`{"version": 1, "servers": {"a": {"all": true, "server": {"command": "x"}}}}`) // mended
	poll()
	if oldNames(s) != "a1" || h.notice != "" {
		t.Fatalf("after the mend: old %q notice %q", oldNames(s), h.notice)
	}
}
