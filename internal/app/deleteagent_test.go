package app

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// d on the one screen: one y/n, drawn before y works; the agent's own process
// ended; the agent forgotten and never offered back; its worktree and branch
// kept. The stop paths themselves (the checked stop, the polite signal) are
// covered with exact arguments in internal/agentops; these tests cover the keys,
// the questions on the screen and what the list does afterwards.

// rowListed reports whether a row of that name is in the list.
func rowListed(m *Model, name string) bool {
	for _, r := range m.agents.AgentRows() {
		if r.Name == name {
			return true
		}
	}
	return false
}

// branchListed reports whether git still has the branch.
func branchListed(t *testing.T, repo, branch string) bool {
	t.Helper()
	return diffGit(t, repo, "branch", "--list", branch) != ""
}

func TestOneScreenDAsksAndYOnlyCountsOnceTheQuestionWasDrawn(t *testing.T) {
	for _, no := range []string{"n", "esc"} {
		s := newFoldScene(t, false, false, true)
		s.m.View()
		s.key("d")
		if !s.m.tv.StopPending() {
			t.Fatalf("d did not ask; notice %q", s.m.notice)
		}
		s.key("y") // typed before the question was drawn
		if !s.m.tv.StopPending() || s.child.EndedByYou {
			t.Fatal("y answered a question that was never on screen")
		}
		if bottom := bottomLine(s.m); !strings.Contains(bottom, "Delete child? y/n") || !strings.Contains(bottom, "worktree and branch are kept") {
			t.Fatalf("bottom line = %q", bottom)
		}
		s.key(no)
		// Its row shows its Arbor name, its tmux session's (tracking NameOf
		// row 2), never its branch's.
		if s.m.tv.StopPending() || s.child.EndedByYou || s.child.Status == tree.StatusKilled || !rowListed(s.m, "child-tmux") {
			t.Errorf("%s changed something: pending %v, node %+v", no, s.m.tv.StopPending(), s.child)
		}
		if got := s.tmuxCallsNamed(t, "if-shell"); len(got) != 0 {
			t.Errorf("%s: tmux was asked to stop something: %v", no, got)
		}
	}
}

func TestOneScreenYDeletesAnAgentArborStartedAndKeepsItsWorktreeAndBranch(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	s.m.View()
	s.key("d")
	s.m.View()
	s.key("y")
	for i := 0; i < 5 && !s.child.EndedByYou; i++ { // the stop runs as a command and answers with a message
		s.m.View()
	}
	n := s.child
	if !n.EndedByYou || n.Status != tree.StatusKilled || n.Paused || n.StoppedByRestart {
		t.Fatalf("node after y = %+v; notice %q", n, s.m.notice)
	}
	if want := "Deleted child. Its worktree and branch " + n.WorktreeBranch + " are kept."; s.m.notice != want {
		t.Errorf("notice = %q, want %q", s.m.notice, want)
	}
	if rowListed(s.m, "child-tmux") {
		t.Errorf("the row is still listed: %v", rowNames(s.m))
	}
	if _, err := os.Stat(s.cwt); err != nil || !branchListed(t, s.a.Path, n.WorktreeBranch) {
		t.Errorf("the worktree or its branch is gone (%v)", err)
	}
	if len(s.actions(t)) != 0 {
		t.Errorf("claude was asked to act: %v", s.actions(t))
	}

	// The process is gone, and later polls (and a restart's R) never bring it
	// back as a row or offer it.
	s.listing(finished("pppp1111", "parent", s.parent.WorktreePath))
	for i := 0; i < 4; i++ {
		pollAndLook(t, s.claudeEnv)
	}
	if rowListed(s.m, "child-tmux") || n.StoppedByRestart || len(s.m.tv.RestoreNodes()) != 0 {
		t.Errorf("the deleted agent came back: rows %v, node %+v", rowNames(s.m), n)
	}
	press(s.m, "R")
	if s.m.tv.RestorePending() || !strings.Contains(s.m.notice, "No agent was stopped by a restart") {
		t.Errorf("R offered something: pending %v, notice %q", s.m.tv.RestorePending(), s.m.notice)
	}
}

// A poll that began before the delete still lists the agent. Its answer must
// not put the row back.
func TestOneScreenAPollThatBeganBeforeTheDeleteDoesNotBringTheRowBack(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	stale := runCmdBounded(s.m.agents.PollNow()) // the answer is still on its way
	s.m.View()
	s.key("d")
	s.m.View()
	s.key("y")
	if !s.child.EndedByYou {
		t.Fatalf("not deleted; notice %q", s.m.notice)
	}
	if _, ok := stale.(agentsview.ClaudePollMsg); !ok {
		t.Fatalf("the poll gave %T", stale)
	}
	s.m.Update(stale)
	if rowListed(s.m, "child-tmux") {
		t.Errorf("a poll from before the delete brought the row back: %v", rowNames(s.m))
	}
}

// A paused agent and one a restart stopped have no process: d forgets them
// after the same y/n, and nothing is stopped.
func TestOneScreenDForgetsAPausedOrRestartStoppedAgent(t *testing.T) {
	for _, kind := range []string{"paused", "restart"} {
		sc := oneScene(t, 110, 34)
		m := sc.m
		n, err := m.tree.AddAgentNode(tree.RootID, "bright-moss", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.Kept, n.AgentRuntime = "term-a", true, tree.RuntimeClaude
		n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.ResumeID = "bright-moss", "%1", 100, "conv-a"
		n.WorktreePath, n.WorktreeBranch = t.TempDir(), "arbor/bright-moss"
		if kind == "paused" {
			n.Paused = true
		} else {
			n.StoppedByRestart = true
		}
		m.agents.SetCursorKey(agentsview.NodeRowKey(m.project.ID, n.ID))
		if !rowListed(m, "bright-moss") {
			t.Fatalf("%s: no row for the agent: %v", kind, rowNames(m))
		}
		m.View()
		press(m, "d")
		if !m.tv.StopPending() {
			t.Fatalf("%s: d did not ask; notice %q", kind, m.notice)
		}
		press(m, "y") // undrawn
		if !m.tv.StopPending() {
			t.Fatalf("%s: an undrawn y answered", kind)
		}
		if bottom := bottomLine(m); !strings.Contains(bottom, "Delete bright-moss? y/n") || !strings.Contains(bottom, "only forgets it") {
			t.Fatalf("%s: bottom line = %q", kind, bottom)
		}
		press(m, "y")
		if !n.EndedByYou || n.Paused || n.StoppedByRestart || rowListed(m, "bright-moss") {
			t.Errorf("%s: node %+v, rows %v", kind, n, rowNames(m))
		}
		if want := "Deleted bright-moss. Its worktree and branch arbor/bright-moss are kept."; m.notice != want {
			t.Errorf("%s: notice = %q", kind, m.notice)
		}
		if len(sc.tmuxCallsNamed(t, "if-shell")) != 0 || len(sc.actions(t)) != 0 {
			t.Errorf("%s: something was stopped", kind)
		}
		if len(m.tv.RestoreNodes()) != 0 {
			t.Errorf("%s: a restart would still offer it", kind)
		}
	}
}

var _ = tea.KeyMsg{}

// d says why in words when it has nothing to do, and asks nothing.
func TestOneScreenDRefusesInPlainWords(t *testing.T) {
	sc := oneScene(t, 110, 34)
	m := sc.m
	for _, c := range []struct{ key, want string }{
		{"claude:ag000001", "still has 2 workers running"},         // a lead with workers going (two of its three are still running)
		{"claude:i0000008", "your own terminals"},                  // a session in a plain terminal
		{"claude:i0000001", "can't tell which process"},            // a tmux agent Arbor has no record of
		{"claude:i0000009", "has no record of that agent"},         // an agent of a folder that is no project's
		{"worker:ag000001:w1", "belongs to its lead"},              // a worker
		{"workers:claude:ag000001", "stands for a lead's workers"}, // the workers line
		{"head:" + sc.a.ID, "Move onto an agent first"},            // a heading
	} {
		m.agents.Inner().CrewOpen = map[string]bool{"claude:ag000001": true}
		m.agents.Inner().OtherOpen = true
		m.agents.SetCursorKey(c.key)
		if row, ok := m.agents.CursorRow(); !ok {
			t.Logf("no row for %q; rows %v", c.key, rowNames(m))
			continue
		} else if row.Key != c.key {
			t.Errorf("cursor is on %q, wanted %q", row.Key, c.key)
		}
		m.notice = ""
		press(m, "d")
		if !strings.Contains(m.notice, c.want) || m.tv.StopPending() {
			t.Errorf("%s: notice %q, pending %v", c.key, m.notice, m.tv.StopPending())
		}
	}
	if len(sc.actions(t)) != 0 {
		t.Errorf("claude was asked to act: %v", sc.actions(t))
	}
}
