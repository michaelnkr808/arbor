package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAPollThatDidNotReadTheScreenNeverEndsATurn(t *testing.T) {
	for _, k := range otherPrograms() {
		t.Run(k.Runtime, func(t *testing.T) {
			ag := turnAgents{}
			at := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
			look := func(p CodexPane) []turnEdge {
				at = at.Add(5 * time.Second)
				return ag.step([]turnSeen{{Key: k.RowKey("a"), Name: "a", Dir: "/work", Read: paneTurnRead(p)}}, at)
			}
			if e := look(CodexPane{State: CodexWorking}); len(e) != 1 || e[0].Edge != workspace.TurnEdgeStart {
				t.Fatalf("no start: %+v", e)
			}
			if e := look(CodexPane{State: CodexIdle}); len(e) != 0 {
				t.Fatalf("one idle look ended it: %+v", e)
			}
			for range 3 {
				if e := look(CodexPane{State: CodexIdle, Unread: true}); len(e) != 0 {
					t.Fatalf("a poll that did not read the screen ended the turn: %+v", e)
				}
			}
			if e := look(CodexPane{State: CodexWorking}); len(e) != 0 {
				t.Fatalf("the same turn goes on, got %+v", e)
			}
			look(CodexPane{State: CodexIdle})
			if e := look(CodexPane{State: CodexIdle}); len(e) != 1 || e[0].Edge != workspace.TurnEdgeEnd {
				t.Fatalf("two idle looks: %+v", e)
			}
		})
	}
}

func TestAnUndoIsRefusedWhileTheScreenOfAnAgentInTheFolderWasNotRead(t *testing.T) {
	for _, k := range otherPrograms() {
		t.Run(k.Runtime, func(t *testing.T) {
			s, _, alpha, _ := newState(t)
			pane := CodexPane{Name: "a", State: CodexIdle, Path: alpha.Path, PaneID: "%1", Runtime: k.Runtime, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true}
			put := func(p CodexPane) {
				s.agents.CodexPanes, s.agents.OpenCodePanes, s.agents.BasicPanes = nil, nil, nil
				switch {
				case k.IsCodex():
					s.agents.CodexPanes = []CodexPane{p}
				case k.IsOpenCode():
					s.agents.OpenCodePanes = []CodexPane{p}
				default:
					s.agents.BasicPanes = []CodexPane{p}
				}
			}
			r := turnUndoReq{dir: alpha.Path, root: alpha.Path}
			put(pane)
			if why := s.undoBusy(r); why != "" {
				t.Fatalf("idle and read: %q", why)
			}
			pane.Unread = true
			put(pane)
			if why := s.undoBusy(r); !strings.Contains(why, "can't tell whether a is working") {
				t.Errorf("idle at an earlier look, not read now: %q", why)
			}
		})
	}
}
