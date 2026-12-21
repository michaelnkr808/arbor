package app

import (
	"strings"
	"testing"
)

// The tester's mix on PR #192: two agents of a project paused and one that
// runs with no row Arbor has linked yet (here: the child, resumed a moment
// ago, still on its "starting" row). On main, w on the heading offered to
// bring the two back. With the starting row counted as an agent w could
// pause, the branch asked "Pause 1 agent?" with nobody it could pause, and y
// paused none: the project could not be brought back from its heading. The
// starting row is skipped with its reason, and the bring-back is offered.
func TestWOnTheHeadingBringsBackTheProjectBesideAStartingRow(t *testing.T) {
	s := resumedScene(t) // the child: a starting row; the parent: not listed
	s.parent.Paused, s.parent.ResumeID = true, "sess-parent"
	third := addClaudeNode(t, s.m, "dddd4444", "third", "idle")
	third.Paused, third.ResumeID = true, "sess-third"
	head := ""
	for _, r := range s.m.agents.AgentRows() {
		if r.Head && r.ProjectID == s.a.ID {
			head = r.Key
		}
	}
	if head == "" {
		t.Fatalf("no heading for the project: %v", rowNames(s.m))
	}
	s.m.agents.SetCursorKey(head)
	s.m.View()
	s.m.notice = ""
	s.key("w")
	b := s.m.pauseAll
	if b == nil || !b.resume || len(b.items) != 2 {
		var items []string
		if b != nil {
			for _, it := range b.items {
				items = append(items, it.name)
			}
		}
		t.Fatalf("w on the heading: notice %q, pane %+v items %v; want the bring-back of parent and third (rows %v)",
			s.m.notice, b != nil && b.resume, items, rowNames(s.m))
	}
	skipped := ""
	for _, sk := range b.skipped {
		skipped += sk.name + ": " + sk.why + "; "
	}
	if !strings.Contains(skipped, ": it is still starting") {
		t.Errorf("the starting child is not skipped as still starting: %q", skipped)
	}
}
