package agentsview

import (
	"strconv"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// bindTo makes listing id the process Arbor recorded on n (tmux session
// tmux, pane %5, pid, a known start on a known server): the tracking rule
// binds them (row 3).
func bindTo(s *State, n *tree.Node, id, tmux string, pid int) claudecode.Session {
	start := "S" + strconv.Itoa(pid)
	n.ClaudeID = id
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: tmux, ID: "%5", First: tracking.Proc{PID: pid, Start: start}}, At: time.Now()})
	s.agents.TmuxNames = map[string]string{id: tmux}
	s.agents.TmuxPanes = map[string]string{id: "%5"}
	s.agents.PanePIDs = map[string]int{id: pid}
	s.agents.restore.starts = map[string]string{id: start}
	s.agents.restore.server, s.agents.restore.serverOK = "srv", true
	sess := claudecode.Session{ID: id, SessionID: "x", Name: tmux, NameByUser: true, PID: pid, Kind: claudecode.KindInteractive}
	s.agents.Sessions = []claudecode.Session{sess}
	return sess
}

// Regression: an agent started again under tmux session fa-2
// (its own name was taken) keeps its own name on its row: from its record
// (tracking.NameOf row 2), also after Arbor is opened again; before its
// record is written it reads the name it was started under (row 3).
func TestAnAgentStartedUnderName2KeepsItsName(t *testing.T) {
	s, h, _, _ := newState(t)
	h.tree = tree.NewManager("Root")
	n, err := h.tree.AddAgentNode(tree.RootID, "fa", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	sess := bindTo(s, n, "term-x", "fa-2", 500)
	if got := s.agentName(sess); got != "fa" {
		t.Errorf("by its record: row name %q, want fa", got)
	}
	sess.Name = "renamed" // the owner renamed it since: that wins
	if got := s.agentName(sess); got != "renamed" {
		t.Errorf("a name the owner gave was replaced: %q", got)
	}
	// A new start this run that tmux gave fa-2, before its record is
	// written: the name it was started under, its --name and session's.
	if err := h.tree.RemoveNode(n.ID); err != nil {
		t.Fatal(err)
	}
	s.agents.Started = map[string]StartedAgent{"fa-2": {At: time.Now(), Pane: "%5", PID: 500, Start: "S500", Server: "srv"}}
	sess.Name = "fa-2" // Arbor's --name, the session's
	if got := s.agentName(sess); got != "fa-2" {
		t.Errorf("by its start: row name %q, want fa-2", got)
	}
}

// Review: a row always shows the agent's own name, never a
// session name it had: back from fa-2 to fa it reads fa (not fa-2), moved
// from fa-3 to fa-4 it reads fa, and a worktree agent in wa-2 reads wa.
func TestARowAlwaysShowsTheAgentsOwnName(t *testing.T) {
	s, h, _, _ := newState(t)
	h.tree = tree.NewManager("Root")
	fa, _ := h.tree.AddAgentNode(tree.RootID, "fa", tree.NodeAgent, "")
	wa, _ := h.tree.AddAgentNode(tree.RootID, "wa", tree.NodeAgent, "")
	wa.Title, wa.WorktreeBranch = "branch: fix the thing", "arbor/wa"
	pid := 500
	check := func(n *tree.Node, tmux, want string) {
		t.Helper()
		pid++
		sess := bindTo(s, n, "term-"+n.ID, tmux, pid)
		if got := s.agentName(sess); got != want {
			t.Errorf("in session %s: row name %q, want %q", tmux, got, want)
		}
	}
	check(fa, "fa", "fa")
	check(fa, "fa-4", "fa")
	check(wa, "wa-2", "wa")
	// An agent whose own name ends in a number keeps it.
	b2, _ := h.tree.AddAgentNode(tree.RootID, "build-2", tree.NodeAgent, "")
	check(b2, "build-2", "build-2")
}
