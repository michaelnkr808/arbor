package tree

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// mainFile is a session file written by main at 83c7ec42, before the process
// fields of a node were grouped into Node.Process: one agent Arbor started in
// a worktree, one it adopted, and one of an earlier build stopped by a restart.
const mainFile = "testdata/session-main-83c7ec42.json"

// TestSessionFileOfMainLoads: a file main wrote loads with every process
// field in Node.Process (and the memory-only ones, never saved, empty).
func TestSessionFileOfMainLoads(t *testing.T) {
	st, err := Load(mainFile)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Process{
		"1.1": {TmuxSession: "keen", TmuxPane: "%3", TmuxPID: 300, ProcServer: "srv-1", PaneStart: "Mon Dec  1 10:00:00 2026",
			AgentPID: 300, AgentStart: "Mon Dec  1 10:00:00 2026", ProcAt: 1764583200000, ClaudeStart: "Mon Dec  1 10:00:00 2026"},
		"1.2": {TmuxSession: "work", TmuxPane: "%7", TmuxPID: 4000, ClaudePID: 4100, ClaudeStart: "Tue Dec  2 09:00:00 2026"},
		"1.3": {TmuxSession: "old", TmuxPane: "%9", TmuxPID: 900, AgentPID: 900, ProcUnknown: true},
	}
	for id, p := range want {
		n := st.Nodes[id]
		if n == nil {
			t.Fatalf("node %s is missing", id)
		}
		if n.Process != p {
			t.Errorf("node %s: process %+v, want %+v", id, n.Process, p)
		}
	}
	if n := st.Nodes["1.1"]; n.ClaudeID != "a1" || n.WorktreePath != "/w/keen" || n.ResumeID != "conv-a" || n.AgentFlags != "--verbose" {
		t.Errorf("node 1.1 lost a field: %+v", n)
	}
	if n := st.Nodes["1.2"]; !n.Outside || n.ClaudeCwd != "/home/proj" || n.AgentName != "hd" {
		t.Errorf("node 1.2 lost a field: %+v", n)
	}
	if n := st.Nodes["1.3"]; !n.StoppedByRestart || !n.SkipPermissions {
		t.Errorf("node 1.3 lost a field: %+v", n)
	}
}

// TestSessionFileRoundTripKeepsMainsForm: what this build saves of a file
// main wrote is the same JSON, key for key (so main reads it back as it
// was), and loads back to the same state. The memory-only process a start
// replaced is not saved.
func TestSessionFileRoundTripKeepsMainsForm(t *testing.T) {
	st, err := Load(mainFile)
	if err != nil {
		t.Fatal(err)
	}
	st.Nodes["1.1"].Process.ReplacedPID, st.Nodes["1.1"].Process.ReplacedStart = 250, "old"
	out := filepath.Join(t.TempDir(), "session.json")
	if err := Save(out, st); err != nil {
		t.Fatal(err)
	}
	read := func(path string) any {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got, want := read(out), read(mainFile); !reflect.DeepEqual(got, want) {
		t.Fatalf("saved file differs from main's:\n got %v\nwant %v", got, want)
	}
	again, err := Load(out)
	if err != nil {
		t.Fatal(err)
	}
	st.Nodes["1.1"].Process.ReplacedPID, st.Nodes["1.1"].Process.ReplacedStart = 0, ""
	if !reflect.DeepEqual(again, st) {
		t.Fatalf("round trip changed the state:\n got %+v\nwant %+v", again.Nodes, st.Nodes)
	}
}
