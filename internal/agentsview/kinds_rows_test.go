package agentsview

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// A paused or stopped record's row carries its record's own word (the
// programs-table step): :restart, the list and the hooks see "codex" for a Codex record
// and the saved word for a program Arbor does not know, which the row also
// shows as a faint mark; never Claude's word for either.
func TestARecordsRowCarriesItsOwnWord(t *testing.T) {
	for word, want := range map[string]string{"": "claude", tree.RuntimeClaude: "claude", tree.RuntimeCodex: "codex", "zzz": "zzz",
		"z z": "unknown", "abcdefghijklmnopqrstuvwxyz": "abcdefghijklmnopqrst"} { // cleaned: programs.Shown
		known := word == "" || word == tree.RuntimeClaude || word == tree.RuntimeCodex
		for _, stopped := range []bool{false, true} {
			d := newHookDesk(t)
			n, err := d.h.tree.AddAgentNode(tree.RootID, "sleeper", tree.NodeAgent, "")
			if err != nil {
				t.Fatal(err)
			}
			n.ClaudeID, n.Kept, n.AgentRuntime = "old", true, word
			n.Paused, n.StoppedByRestart = !stopped, stopped
			pollWith(d.s, d.alpha, claudecode.StateWorking)
			var row Row
			for _, r := range d.s.treeRows() {
				if r.NodeID == n.ID {
					row = r
				}
			}
			if row.Key != NodeRowKey(d.alpha.ID, n.ID) || row.Runtime != "" {
				t.Fatalf("word %q: row key %q runtime %q", word, row.Key, row.Runtime)
			}
			if (row.Mark != "") == known || !known && !strings.HasPrefix(row.Mark, want+" ") {
				t.Errorf("word %q: mark %q", word, row.Mark)
			}
			listed, _ := d.s.listedRow(liveRecords{m: d.s, f: d.s.readWhoFacts()}, d.s.readWhoFacts(), projectNames(d.s.treeRows()), row).ListAgent()
			if listed.Program != want {
				t.Errorf("word %q stopped %v: list program %q, want %q", word, stopped, listed.Program, want)
			}
			for _, r := range d.s.RestartRows() {
				if r.Key == row.Key && (r.Runtime != want || !r.NodeRow) {
					t.Errorf("word %q: restart row runtime %q node row %v", word, r.Runtime, r.NodeRow)
				}
			}
			a, _ := d.s.hookAgents()(common.AgentEvent{Kind: common.EventFinished, Name: "sleeper", Key: row.Key})
			if a.Program != want {
				t.Errorf("word %q stopped %v: program %q, want %q", word, stopped, a.Program, want)
			}
		}
	}
}

// A hook event whose key no row has gets its program from the key: never
// Claude's for an unknown program's key. A running record of a program Arbor
// does not know has no row: its event gives the record's cleaned word, as
// list --json would.
func TestAHookEventsProgramFromItsKey(t *testing.T) {
	d := newHookDesk(t)
	for id, word := range map[string]string{"live": "zzz", "odd": "z z"} {
		n, err := d.h.tree.AddAgentNode(tree.RootID, id, tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.Kept, n.AgentRuntime = id, true, word
	}
	for key, want := range map[string]string{"unknown:live": "zzz", "unknown:odd": "unknown"} {
		if a, _ := d.s.hookAgents()(common.AgentEvent{Kind: common.EventFinished, Name: "x", Key: key}); a.Program != want {
			t.Errorf("key %q: program %q, want %q", key, a.Program, want)
		}
	}
	for key, want := range map[string]string{"claude:gone": "claude", "codex:gone": "codex", "unknown:gone": "unknown", "opencode:gone": "opencode", "tmux:gone": "claude"} {
		if a, _ := d.s.hookAgents()(common.AgentEvent{Kind: common.EventFinished, Name: "gone", Key: key}); a.Program != want {
			t.Errorf("key %q: program %q, want %q", key, a.Program, want)
		}
	}
}

// A record's key (tracking.RecordKey) is its row's key, for a listed Claude
// session and a Codex pane alike, so the record and its row are one agent
// after any reload (keys are not saved).
func TestARecordsKeyIsItsRowsKey(t *testing.T) {
	s, _, _, _ := newState(t)
	sess := claudecode.Session{ID: "S1", SessionID: "conv", State: claudecode.StateIdle}
	claudeRow := s.sessionRow(s.readWhoFacts(), sess)
	codexRow := s.codexRow(CodexPane{Name: "cx1", State: CodexIdle, PaneID: "%1", Path: "/w"})
	for _, c := range []struct {
		node *tree.Node
		row  string
	}{
		{&tree.Node{Type: tree.NodeAgent, ClaudeID: "S1", AgentRuntime: tree.RuntimeClaude}, claudeRow.Key},
		{&tree.Node{Type: tree.NodeAgent, ClaudeID: "S1"}, claudeRow.Key},
		{&tree.Node{Type: tree.NodeAgent, ClaudeID: "cx1", AgentRuntime: tree.RuntimeCodex}, codexRow.Key},
	} {
		if got := tracking.RecordKey(c.node); got != c.row || nodeKey(c.node) != c.row {
			t.Errorf("word %q: record key %q, row key %q", c.node.AgentRuntime, got, c.row)
		}
	}
	// No row of any program is ever an unknown program's record's key.
	if k := tracking.RecordKey(&tree.Node{Type: tree.NodeAgent, ClaudeID: "S1", AgentRuntime: "zzz"}); k == claudeRow.Key || strings.HasPrefix(k, "tmux:") {
		t.Errorf("an unknown program's record has key %q", k)
	}
}

func TestAFoldedRecordSavedStoppedByARestartHasNoRowAndIsNotCounted(t *testing.T) {
	s, h, _, _ := newState(t)
	scratch := tree.NewManager("root")
	n, err := scratch.AddAgentNode(tree.RootID, "keen-cedar", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.Status, n.StoppedByRestart = "S1", true, tree.StatusFolded, true
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, scratch.State()); err != nil {
		t.Fatal(err)
	}
	loaded, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if h.tree, err = tree.NewManagerFromState(loaded); err != nil {
		t.Fatal(err)
	}
	for _, r := range s.treeRows() {
		if r.NodeID == n.ID {
			t.Errorf("a folded record has a row: %+v", r)
		}
	}
	if got := s.RestoreNote(); got != "" {
		t.Errorf("note = %q, want none", got)
	}
}

func TestFoldingARestartStoppedAgentTakesItsRowAway(t *testing.T) {
	s, h, _, _ := newState(t)
	n, err := h.tree.AddAgentNode(tree.RootID, "keen-cedar", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.WorktreePath, n.StoppedByRestart = "S1", true, "/h/worktrees/p1/keen", true
	hasRow := func() bool {
		for _, r := range s.treeRows() {
			if r.NodeID == n.ID {
				return true
			}
		}
		return false
	}
	if !hasRow() || s.RestoreNote() == "" {
		t.Fatal("a restart-stopped agent has no row or is not counted before the fold")
	}
	if err := h.tree.FoldAgent(n.ID, "done"); err != nil {
		t.Fatal(err)
	}
	if hasRow() || s.RestoreNote() != "" {
		t.Errorf("after the fold: row %v, note %q", hasRow(), s.RestoreNote())
	}
}

// The bottom line counts only what R brings back: a restart-stopped record of
// a program Arbor can't bring back (an unknown word, or OpenCode for now) is
// left out, next to a Claude one and alone. Codex is left out too.
func TestTheLineLeavesOutAProgramRCantBringBack(t *testing.T) {
	for _, word := range []string{"zzz", "opencode", tree.RuntimeCodex} {
		s, h, _, _ := newState(t)
		o, _ := h.tree.AddAgentNode(tree.RootID, "keen-cedar", tree.NodeAgent, "")
		o.StoppedByRestart, o.AgentRuntime = true, word
		if got := s.RestoreNote(); got != "" {
			t.Errorf("word %q alone: note = %q, want none", word, got)
		}
		n, _ := h.tree.AddAgentNode(tree.RootID, "bright-moss", tree.NodeAgent, "")
		n.StoppedByRestart = true
		if got := s.RestoreNote(); got != "1 agent stopped by a restart · R restores it" {
			t.Errorf("word %q beside a Claude one: note = %q", word, got)
		}
		c, _ := h.tree.AddAgentNode(tree.RootID, "calm-fir", tree.NodeAgent, "")
		c.StoppedByRestart = true
		if got := s.RestoreNote(); got != "2 agents stopped by a restart · R restores them" {
			t.Errorf("word %q beside two Claude ones: note = %q", word, got)
		}
	}
}
