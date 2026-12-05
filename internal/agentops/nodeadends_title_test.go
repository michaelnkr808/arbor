package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// An agent Arbor started keeps its title: while the poll lists it without its
// tmux session (a resumed agent right after the start), the listing's own
// generated name does not replace the title; once the session is tied to it,
// the session's name is the title again.
func TestAnAgentKeepsItsTitleWhenTheListingHasAnotherName(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, lead("L1", "a1-9b", "working"))
	st.SyncClaudeNodes(time.Now())
	n := nodeWithKey(t, h, "claude:L1")
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "a1-9b", "%7", 4242

	// Paused, then resumed: the listing names it by Claude's own generated
	// name and has no tmux session for it yet.
	e := lead("L1", "a1-f4", "working")
	e.TmuxName = ""
	polled(h, e)
	st.SyncClaudeNodes(time.Now())
	if n.Title != "a1-9b" {
		t.Errorf("title = %q, want it kept as a1-9b", n.Title)
	}
	polled(h, lead("L1", "a1-9b", "working"))
	st.SyncClaudeNodes(time.Now())
	if n.Title != "a1-9b" {
		t.Errorf("title = %q after the session was found", n.Title)
	}
	// An agent Arbor did not start still takes its name from the listing.
	polled(h, lead("L2", "other", "idle"))
	st.SyncClaudeNodes(time.Now())
	o := nodeWithKey(t, h, "claude:L2")
	polled(h, AgentEntry{Key: "claude:L2", Runtime: tree.RuntimeClaude, ID: "L2", Name: "renamed", State: "idle"})
	st.SyncClaudeNodes(time.Now())
	if o.Title != "renamed" {
		t.Errorf("title = %q, want renamed", o.Title)
	}
}
