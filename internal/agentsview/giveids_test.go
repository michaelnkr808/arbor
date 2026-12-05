package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

// Two processes of one conversation (Arbor's agent, and a claude --resume of
// its conversation the owner ran in another terminal) used to share the id
// "term-<conversation>": one row key for two processes, so the list showed a
// ghost row and the agent's record took the other process's place. Each gets its own id now; the lower pid
// keeps the plain one, unless the other is a process Arbor started.
func TestTwoProcessesOfOneConversationGetTheirOwnIDs(t *testing.T) {
	list := []claudecode.Session{
		{SessionID: "conv", PID: 500}, // the hand copy, started later
		{SessionID: "conv", PID: 300}, // Arbor's agent
		{SessionID: "other", PID: 10},
		{ID: "short", SessionID: "conv", PID: 700}, // one claude gave an id keeps it
	}
	GiveIDs(list, nil)
	want := []string{"term-conv-pid500", "term-conv", "term-other", "short"}
	for i, w := range want {
		if list[i].ID != w {
			t.Errorf("session %d (pid %d) got id %q, want %q", i, list[i].PID, list[i].ID, w)
		}
	}
	// Alone, a conversation's process keeps the plain id, as before.
	one := []claudecode.Session{{SessionID: "conv", PID: 500}}
	GiveIDs(one, nil)
	if one[0].ID != "term-conv" {
		t.Errorf("a lone session got %q", one[0].ID)
	}

	// The process Arbor started keeps the plain id even when it is the newer
	// (a hand copy running before a :restart), so the agent's key stays its own.
	both := []claudecode.Session{{SessionID: "conv", PID: 500}, {SessionID: "conv", PID: 7777}}
	GiveIDs(both, map[int]bool{7777: true})
	if both[1].ID != "term-conv" || both[0].ID != "term-conv-pid500" {
		t.Errorf("Arbor's process got %q, the hand copy %q", both[1].ID, both[0].ID)
	}
	// Start times play no part: a poll that reads one card and not the other
	// gives the same ids.
	late := []claudecode.Session{{SessionID: "conv", PID: 500, Started: time.Unix(10, 0)}, {SessionID: "conv", PID: 300}}
	GiveIDs(late, nil)
	if late[1].ID != "term-conv" {
		t.Errorf("the lower pid lost the plain id to a start time: %q", late[1].ID)
	}
}
