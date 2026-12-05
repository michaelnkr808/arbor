package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests are about what the agentops package uses of the Agents view (decision
// 79): which agents it lists for a project.

func entryKeys(entries []TreeEntry) []string {
	var keys []string
	for _, e := range entries {
		keys = append(keys, e.Key)
	}
	return keys
}

func entryFor(t *testing.T, entries []TreeEntry, key string) TreeEntry {
	t.Helper()
	for _, e := range entries {
		if e.Key == key {
			return e
		}
	}
	t.Fatalf("no entry %q in %q", key, entryKeys(entries))
	return TreeEntry{}
}

func TestTreeEntriesAreTheAgentsFiledUnderTheOpenProject(t *testing.T) {
	s, _, alpha, beta := newState(t)
	// A worktree agent: its folder lies inside alpha's, so it is filed there.
	wt := alpha.Path + "/.claude/worktrees/arbor-w"
	inWorktree := session("w1", claudecode.StateWorking)
	inWorktree.Cwd = wt
	tmux := claudecode.Session{ID: "t3", Name: "t3", Kind: claudecode.KindInteractive, PID: 33, State: claudecode.StateIdle, Started: time.Now()}
	terminal := claudecode.Session{ID: "t4", Name: "t4", Kind: claudecode.KindInteractive, PID: 44, State: claudecode.StateWorking, Started: time.Now()}
	place(s, map[string]workspace.Project{
		"a1": alpha, "b1": beta, "t3": alpha, "t4": alpha,
	}, session("a1", claudecode.StateWorking), session("b1", claudecode.StateWorking), tmux, terminal)
	a := &s.agents
	groups := groupSessions(s.host.Workspace(), []claudecode.Session{inWorktree})
	a.Sessions = append(a.Sessions, inWorktree)
	a.Groups["w1"] = groups["w1"]
	a.TmuxNames = map[string]string{"a1": "a1", "w1": "w1", "t3": "agent-three"}
	a.CodexPanes = []CodexPane{
		{Name: "cx-alpha", State: CodexNeedsYou, PaneID: "%9", Path: alpha.Path, ProjectID: alpha.ID, ProjectName: "alpha", Found: true},
		{Name: "cx-beta", State: CodexWorking, PaneID: "%10", Path: beta.Path, ProjectID: beta.ID, ProjectName: "beta", Found: true},
	}

	entries := s.TreeEntries()
	got := strings.Join(entryKeys(entries), " ")
	for _, want := range []string{"claude:a1", "claude:w1", "claude:t3", "codex:cx-alpha"} {
		if !strings.Contains(got, want) {
			t.Errorf("entries %q lack %q", got, want)
		}
	}
	for _, not := range []string{"claude:b1", "codex:cx-beta", "claude:t4"} {
		if strings.Contains(got, not) {
			t.Errorf("entries %q hold %q, which is filed elsewhere or is a terminal Arbor can't open", got, not)
		}
	}
	w := entryFor(t, entries, "claude:w1")
	if w.Runtime != tree.RuntimeClaude || w.ID != "w1" || w.Worktree != wt {
		t.Errorf("the worktree agent = %+v", w)
	}
	cx := entryFor(t, entries, "codex:cx-alpha")
	if cx.Runtime != tree.RuntimeCodex || cx.ID != "cx-alpha" || cx.State != "needs-you" || cx.Worktree != alpha.Path {
		t.Errorf("the Codex agent = %+v", cx)
	}
	if e := entryFor(t, entries, "claude:t3"); e.TmuxName != "agent-three" || e.Name != "agent-three" {
		t.Errorf("the tmux agent = %+v", e)
	}
}

func TestTreeEntriesNestWorkersUnderTheirLeadEvenWhenFolded(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle,
		worker("w1", "write docs", false, crew.Report{}),
		worker("w2", "fix bug", true, doneReport),
		worker("w3", "pick a name", false, blockedReport("r1", "which name?")))
	// A second lead, with nothing blocked: the Agents view folds its workers
	// away by default; the Tree lists them anyway.
	place(s, map[string]workspace.Project{"L1": alpha, "L2": alpha}, session("L1", claudecode.StateIdle), session("L2", claudecode.StateIdle))
	s.agents.Crews["L2"] = crew.Lead{Workers: []crew.Worker{worker("x1", "quiet job", false, crew.Report{})}}
	if hasRow(s, "worker:L2:x1") {
		t.Fatal("the Agents view should keep the workers folded")
	}
	entries := s.TreeEntries()
	if e := entryFor(t, entries, "worker:L2:x1"); e.ParentKey != "claude:L2" || e.State != "working" {
		t.Errorf("the folded worker = %+v", e)
	}
	if got := strings.Join(entryKeys(entries), " "); !strings.HasPrefix(got, "claude:L1 ") {
		t.Fatalf("entries = %q, want the lead first", got)
	}
	lead := entryFor(t, entries, "claude:L1")
	if lead.State != "needs-you" {
		t.Errorf("a lead with a blocked worker is %q, want needs-you", lead.State)
	}
	for key, state := range map[string]string{"worker:L1:w1": "working", "worker:L1:w2": "done", "worker:L1:w3": "needs-you"} {
		e := entryFor(t, entries, key)
		if !e.Worker || e.ParentKey != "claude:L1" || e.State != state {
			t.Errorf("%s = %+v, want a %s worker of the lead", key, e, state)
		}
	}
	if hasRow(s, "worker:L2:x1") {
		t.Error("listing the Tree's rows changed what the Agents view shows")
	}
	if !strings.Contains(entryFor(t, entries, "worker:L1:w3").Name, "pick a name") {
		t.Errorf("a worker is named by its description: %+v", entryFor(t, entries, "worker:L1:w3"))
	}
}
