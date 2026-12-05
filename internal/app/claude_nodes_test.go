package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// ---- starting a session with c ----

// ---- node status follows the session ----

func TestDoneSessionCanGoOnWorking(t *testing.T) {
	e := newClaudeEnv(t)
	node := addClaudeNode(t, e.m, "aaaa1111", "arbor-x", "working")
	e.listing(finished("aaaa1111", "arbor-x", e.a.Path))
	e.poll(t)
	e.listing(working("aaaa1111", "arbor-x", e.a.Path))
	e.poll(t)
	if node.Status != tree.StatusRunning {
		t.Errorf("after attaching and continuing, the node is %s, want running", node.Status)
	}
}

func TestSessionRemovedOnlyAfterASuccessfulPoll(t *testing.T) {
	e := newClaudeEnv(t)
	node := addClaudeNode(t, e.m, "aaaa1111", "arbor-x", "working")
	_ = e.m.tree.SetClaudeState(node.ID, "working", tree.StatusRunning)
	e.listing() // claude no longer lists it...

	// ...but the poll failed, so nobody knows.
	e.set("agents.fail", "1")
	e.poll(t)
	if node.Status == tree.StatusKilled {
		t.Fatal("a failed poll marked the session removed")
	}

	// Three successful polls in a row without it: gone. Fewer is not enough.
	for i := 1; i <= 2; i++ {
		e.poll(t)
		if node.Status == tree.StatusKilled {
			t.Fatalf("removed after only %d missing polls", i)
		}
	}
	e.poll(t)
	if node.Status != tree.StatusKilled {
		t.Fatalf("status = %s, want killed after three successful polls without the session", node.Status)
	}
	if got := common.NodeStateWords(node); got != "ended" {
		t.Errorf("words = %q, want ended", got)
	}
	if text := dayLog(t, e); !strings.Contains(text, `Claude session "arbor-x" removed`) {
		t.Errorf("no removed line:\n%s", text)
	}
}

func TestSeeingTheSessionAgainResetsTheMissCount(t *testing.T) {
	e := newClaudeEnv(t)
	node := addClaudeNode(t, e.m, "aaaa1111", "arbor-x", "working")
	other := working("bbbb2222", "other", e.a.Path) // keeps the list non-empty
	for round := 0; round < 3; round++ {
		e.listing(other)
		e.poll(t)
		e.poll(t) // two misses...
		e.listing(other, working("aaaa1111", "arbor-x", e.a.Path))
		e.poll(t) // ...then seen again
	}
	if node.Status == tree.StatusKilled {
		t.Error("misses that were not in a row removed the node")
	}
}

func TestOneEmptyListAfterANonEmptyOneRemovesNothing(t *testing.T) {
	e := newClaudeEnv(t)
	node := addClaudeNode(t, e.m, "aaaa1111", "arbor-x", "working")
	e.listing(working("aaaa1111", "arbor-x", e.a.Path))
	e.poll(t)
	e.listing() // claude suddenly lists nothing at all
	for i := 0; i < 2; i++ {
		e.poll(t)
	}
	if node.Status == tree.StatusKilled {
		t.Fatal("an empty list after a non-empty one removed a node")
	}
	if e.m.agents.Inner().PollErr == "" {
		t.Error("no quiet note about the odd empty list")
	}
	if len(e.m.agents.Inner().Sessions) != 1 {
		t.Error("the last good list was dropped")
	}
	// A real list in between starts the count over.
	e.listing(working("aaaa1111", "arbor-x", e.a.Path))
	e.poll(t)
	e.listing()
	e.poll(t)
	e.poll(t)
	if len(e.m.agents.Inner().Sessions) != 1 {
		t.Error("two empty lists in a row were believed after a reset")
	}
}

func TestAStreakOfEmptyListsIsBelievedAndEndsTheNodes(t *testing.T) {
	e := newClaudeEnv(t)
	node := addClaudeNode(t, e.m, "aaaa1111", "arbor-x", "working")
	e.listing(working("aaaa1111", "arbor-x", e.a.Path))
	e.poll(t)
	e.listing() // the user removed every session
	for i := 0; i < 6; i++ {
		e.poll(t)
	}
	if len(e.m.agents.Inner().Sessions) != 0 {
		t.Error("the stale list stayed forever")
	}
	if node.Status != tree.StatusKilled {
		t.Errorf("node = %s, want killed after a believed empty list", node.Status)
	}
}

func TestFirstPollNeverRemovesAnEmptyStartupList(t *testing.T) {
	// Before any poll worked there is no list to judge by.
	e := newClaudeEnv(t)
	node := addClaudeNode(t, e.m, "aaaa1111", "arbor-x", "working")
	e.m.tv.SyncClaudeNodes(time.Now())
	if node.Status == tree.StatusKilled {
		t.Error("a node was removed before any poll had worked")
	}
}

// ---- tree rules in the app ----

func TestRehomingIsNotBlockedByClaudeNodes(t *testing.T) {
	e := newClaudeEnv(t)
	node := addClaudeNode(t, e.m, "aaaa1111", "arbor-x", "working")
	_ = e.m.tree.SetClaudeState(node.ID, "working", tree.StatusRunning)
	ownProjectIs(t, e.m, e.b)
	if e.m.ProjectID() != e.b.ID {
		t.Error("a running Claude session blocked the window's project changing")
	}
	// Back again: the link is the one Arbor kept for the project while it
	// was not open (every listed project's tree is held), with the state the
	// last poll saw; the next poll brings it up to date.
	ownProjectIs(t, e.m, e.a)
	back := claudeNodeOf(t, e.m)
	if back != node || back.Status != tree.StatusRunning || back.ClaudeID != "aaaa1111" {
		t.Errorf("after the round trip the node is %s (%s)", back.Status, back.ClaudeID)
	}
}

// ---- the daily log ----

// dayLog reads today's log.
func dayLog(t *testing.T, e *claudeEnv) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func TestPersistedStateAvoidsADuplicateLogLineAfterRestart(t *testing.T) {
	e := newClaudeEnv(t)
	addClaudeNode(t, e.m, "aaaa1111", "arbor-x", "needs-you")
	e.listing(blocked("aaaa1111", "arbor-x", e.a.Path))
	e.poll(t)
	if strings.Contains(dayLog(t, e), "needs you") {
		t.Errorf("a state that did not change was logged again:\n%s", dayLog(t, e))
	}
}
