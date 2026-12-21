package tracking

import (
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// Which records the rule binds by process, which listings it binds, which
// records it follows not at all, and each one's row key, by runtime word.
func TestKindsByRuntimeWord(t *testing.T) {
	for _, c := range []struct {
		word                    string
		binds, follows, nothing bool
		key, tmuxKey            string
	}{
		{"", true, true, false, "claude:a", "tmux:keen"},
		{tree.RuntimeClaude, true, true, false, "claude:a", "tmux:keen"},
		{tree.RuntimeCodex, false, true, false, "codex:a", "codex:tmux:keen"},
		{"opencode", false, true, false, "opencode:a", "opencode:tmux:keen"},
		{"zzz", false, false, true, "unknown:a", "unknown:tmux:keen"},
		{"tmux", false, false, true, "unknown:a", "unknown:tmux:keen"},
	} {
		n := &tree.Node{Type: tree.NodeAgent, ClaudeID: "a", AgentRuntime: c.word}
		if BindsByProcess(n) != c.binds || ListsByProcess(c.word) != c.binds || FollowsNothing(n) != c.nothing {
			t.Errorf("word %q: binds %v lists %v nothing %v", c.word, BindsByProcess(n), ListsByProcess(c.word), FollowsNothing(n))
		}
		if got := RecordKey(n); got != c.key {
			t.Errorf("word %q: key %q, want %q", c.word, got, c.key)
		}
		n.ClaudeID = "tmux:keen"
		if got := RecordKey(n); got != c.tmuxKey {
			t.Errorf("word %q: tmux-named key %q, want %q", c.word, got, c.tmuxKey)
		}
		n.LiveKey = "claude:listed"
		if got := RecordKey(n); got != "claude:listed" {
			t.Errorf("word %q: the key it lists under now is not first: %q", c.word, got)
		}
		n.Type = tree.NodeCrewWorker
		if BindsByProcess(n) || FollowsNothing(n) {
			t.Errorf("word %q: a worker counted as an agent record", c.word)
		}
	}
	if BindsByProcess(nil) || FollowsNothing(nil) {
		t.Error("nil is no record")
	}
	if RecordKey(&tree.Node{Type: tree.NodeAgent, AgentRuntime: "zzz"}) != "" {
		t.Error("a record with no id has a key")
	}
}

// A reload drops the key a record lists under (LiveKey is not saved): its
// key from its program and id is the same one again, for every program, so a
// selected row is found again; no key needs moving over.
func TestARecordsKeyAfterAReload(t *testing.T) {
	m := tree.NewManager("root")
	want := map[string]string{}
	for word, id := range map[string]string{tree.RuntimeClaude: "S1", tree.RuntimeCodex: "cx", "zzz": "Z1"} {
		n, err := m.AddAgentNode(m.State().RootID, word, tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.Kept, n.AgentRuntime = id, true, word
		n.LiveKey = RecordKey(n)
		want[n.ID] = n.LiveKey
	}
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, m.State()); err != nil {
		t.Fatal(err)
	}
	st, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for id, key := range want {
		n := st.Nodes[id]
		if n.LiveKey != "" || RecordKey(n) != key {
			t.Errorf("%s: live key %q kept, key %q after the reload, want %q", n.Title, n.LiveKey, RecordKey(n), key)
		}
	}
}
