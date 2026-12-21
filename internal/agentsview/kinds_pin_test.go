package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Pins of what the Agents view does today by an agent record's runtime word
// (before the programs table drives it): the words a record can carry today are "", "claude" and
// "codex". These pass on main and are not edited by the change.

// The row key of a record, and the row key of a notice's snapshot id.
func TestPinKindRowKeys(t *testing.T) {
	for word, want := range map[string]string{"": "claude:a", tree.RuntimeClaude: "claude:a", tree.RuntimeCodex: "codex:a"} {
		n := &tree.Node{Type: tree.NodeAgent, ClaudeID: "a", AgentRuntime: word}
		if got := nodeKey(n); got != want {
			t.Errorf("word %q: key %q, want %q", word, got, want)
		}
		n.ClaudeID = "tmux:keen"
		wantTmux := "tmux:keen"
		if word == tree.RuntimeCodex {
			wantTmux = "codex:tmux:keen"
		}
		if got := nodeKey(n); got != wantTmux {
			t.Errorf("word %q: tmux-named key %q, want %q", word, got, wantTmux)
		}
	}
	if rowKeyOf("S1") != "claude:S1" || rowKeyOf("codex:keen") != "codex:keen" {
		t.Errorf("rowKeyOf: %q %q", rowKeyOf("S1"), rowKeyOf("codex:keen"))
	}
}

// A paused record of each word is a row of its own (its node's row key):
// :restart sees it as a record's row, paused; the list and the hooks give it
// its program (Claude Code for "" and "claude"); the Tree's entries leave it
// out. A hook event of a key no row has is Claude's unless the key is a
// Codex one.
func TestPinKindPausedRecordRows(t *testing.T) {
	for _, word := range []string{"", tree.RuntimeClaude, tree.RuntimeCodex} {
		d := newHookDesk(t)
		n, err := d.h.tree.AddAgentNode(tree.RootID, "sleeper", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.Kept, n.Paused, n.AgentRuntime = "old", true, true, word
		pollWith(d.s, d.alpha, claudecode.StateWorking)
		key := ""
		for _, r := range d.s.treeRows() {
			if r.NodeID == n.ID {
				key = r.Key
			}
		}
		if key != NodeRowKey(d.alpha.ID, n.ID) {
			t.Fatalf("word %q: row key %q", word, key)
		}
		found := false
		for _, r := range d.s.RestartRows() {
			if r.Key == key {
				found = true
				if !r.NodeRow || r.State != "paused" {
					t.Errorf("word %q: restart row %+v", word, r)
				}
			}
		}
		if !found {
			t.Errorf("word %q: no restart row", word)
		}
		for _, e := range d.s.TreeEntriesByProject()[d.alpha.ID] {
			if e.Key == key {
				t.Errorf("word %q: a tree entry for a record's row", word)
			}
		}
		a, _ := d.s.hookAgents()(common.AgentEvent{Kind: common.EventFinished, Name: "sleeper", Key: key})
		want := "claude"
		if word == tree.RuntimeCodex {
			want = "codex"
		}
		if a.Program != want || a.State != "paused" {
			t.Errorf("word %q: hook agent program %q state %q", word, a.Program, a.State)
		}
	}
	d := newHookDesk(t)
	for key, want := range map[string]string{"claude:gone": "claude", "codex:gone": "codex", "tmux:gone": "claude"} {
		if a, _ := d.s.hookAgents()(common.AgentEvent{Kind: common.EventFinished, Name: "gone", Key: key}); a.Program != want {
			t.Errorf("key %q: program %q, want %q", key, a.Program, want)
		}
	}
}
