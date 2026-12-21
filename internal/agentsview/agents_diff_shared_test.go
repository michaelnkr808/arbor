package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func sharedRig(t *testing.T) *diffRig {
	t.Helper()
	r := newDiffRig(t, false)
	r.node.ClaudeCwd = r.s.agents.Sessions[0].Cwd
	return r
}

func TestDiffOfAnAgentInASharedFolderShowsTheFoldersChangesWithNoWarningWhenAlone(t *testing.T) {
	r := sharedRig(t)
	dir := r.node.ClaudeCwd
	r.d(t)
	if got := strings.Join(r.g.calls, "|"); got != "statrepo "+dir+"|diffrepo "+dir {
		t.Fatalf("D asked git for %q", got)
	}
	pane, ok := r.s.diffPane(100, 20)
	if !ok || !strings.Contains(pane, "against HEAD") || !strings.Contains(pane, "b.go") {
		t.Fatalf("pane (%v):\n%s", ok, pane)
	}
	if strings.Contains(pane, "whole folder") || strings.Contains(pane, "may include") {
		t.Errorf("a warning for an agent alone in its folder:\n%s", pane)
	}
	r.g.calls = nil
	r.d(t)
	r.d(t)
	if _, ok := r.s.diffPane(100, 20); ok || len(r.g.calls) != 0 {
		t.Errorf("second D: pane on %v, git calls %v", ok, r.g.calls)
	}
}

func TestDiffOfAnAgentInASharedFolderNamesTheOthersWorkingThere(t *testing.T) {
	r := sharedRig(t)
	a := &r.s.agents
	a.Sessions = append(a.Sessions,
		claudecode.Session{ID: "B1", Name: "bee", Cwd: r.node.ClaudeCwd, Kind: claudecode.KindInteractive, State: claudecode.StateWorking},
		claudecode.Session{ID: "C1", Name: "cee", Cwd: "/elsewhere/proj", Kind: claudecode.KindInteractive, State: claudecode.StateWorking},
		claudecode.Session{ID: "D1", Name: "dee", Cwd: r.node.ClaudeCwd, Kind: claudecode.KindInteractive, State: claudecode.StateDone})
	a.Groups["B1"], a.Groups["C1"], a.Groups["D1"] = a.Groups["A1"], a.Groups["A1"], a.Groups["A1"]
	r.s.SetCursorKey("claude:A1")
	r.d(t)
	pane, ok := r.s.diffPane(120, 20)
	if !ok {
		t.Fatal("no diff pane")
	}
	if !strings.Contains(pane, "whole folder's changes") || !strings.Contains(pane, "work by bee") {
		t.Errorf("no warning naming the other agent:\n%s", pane)
	}
	if strings.Contains(pane, "cee") || strings.Contains(pane, "dee") || strings.Contains(pane, "this agent's") {
		t.Errorf("the warning names an agent of another folder or a finished one, or claims the changes:\n%s", pane)
	}
}

func TestNotesOfAnAgentInASharedFolderGoToTheAgentTheDiffWasOpenedFrom(t *testing.T) {
	r := sharedRig(t)
	r.d(t)
	if r.s.agents.Diff.Owner == "" {
		t.Error("the diff of an agent in a shared folder has no notes owner")
	}
}

func TestTheOthersInASharedFolderAreNamedAtNarrowAndWideWidths(t *testing.T) {
	for _, width := range []int{60, 120} {
		r := sharedRig(t)
		a := &r.s.agents
		a.Sessions = append(a.Sessions,
			claudecode.Session{ID: "B1", Name: "bee-the-builder", Cwd: r.node.ClaudeCwd, Kind: claudecode.KindInteractive, State: claudecode.StateWorking},
			claudecode.Session{ID: "C1", Name: "cee-the-checker", Cwd: r.node.ClaudeCwd, Kind: claudecode.KindInteractive, State: claudecode.StateIdle})
		a.Groups["B1"], a.Groups["C1"] = a.Groups["A1"], a.Groups["A1"]
		r.s.SetCursorKey("claude:A1")
		r.d(t)
		pane, ok := r.s.diffPane(width, 20)
		if !ok {
			t.Fatalf("width %d: no diff pane", width)
		}
		flat := strings.Join(strings.Fields(pane), " ")
		if !strings.Contains(flat, "bee-the-builder, cee-the-checker") {
			t.Errorf("width %d: names lost:\n%s", width, pane)
		}
	}
}

func TestAnAgentInAFoldedProjectIsStillNamed(t *testing.T) {
	r := sharedRig(t)
	a := &r.s.agents
	a.Sessions = append(a.Sessions,
		claudecode.Session{ID: "B1", Name: "bee", Cwd: r.node.ClaudeCwd, Kind: claudecode.KindInteractive, State: claudecode.StateWorking})
	a.Groups["B1"] = a.Groups["A1"]
	r.s.SetCursorKey("claude:A1")
	r.d(t)
	rows := r.s.agentRowsWith(true)
	for _, x := range rows {
		if x.Head {
			r.s.setFolded(x.ProjectID, true)
		}
	}
	if names := r.s.folderCompany("claude:A1", r.node.ClaudeCwd); len(names) != 1 || names[0] != "bee" {
		t.Errorf("names with the project folded: %v", names)
	}
}

func TestNotesFromASharedFolderDiffGoOnlyToTheAgentItWasOpenedFrom(t *testing.T) {
	r := sharedRig(t)
	a := &r.s.agents
	a.Sessions = append(a.Sessions,
		claudecode.Session{ID: "B1", Name: "bee", Cwd: r.node.ClaudeCwd, Kind: claudecode.KindInteractive, State: claudecode.StateWorking})
	a.Groups["B1"] = a.Groups["A1"]
	nb, err := r.h.tree.AddAgentNode(tree.RootID, "agent two", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	nb.ClaudeID, nb.ClaudeCwd = "B1", r.node.ClaudeCwd
	r.node.Process.TmuxPane, nb.Process.TmuxPane = "%1", "%2"
	r.s.SetCursorKey("claude:A1")
	r.d(t)
	ownerA := r.s.agents.Diff.Owner
	if ownerA == "" || ownerA != r.s.notesOwner("claude:A1") || ownerA == r.s.notesOwner("claude:B1") {
		t.Errorf("owners: diff %q, A %q, B %q", ownerA, r.s.notesOwner("claude:A1"), r.s.notesOwner("claude:B1"))
	}
	if r.s.notesTwin(ownerA) != "" {
		t.Error("two agents of one folder in different panes are taken for twins")
	}
}
