package agentsview

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func needsBehindLine(t *testing.T, id string) (*State, string, Row) {
	t.Helper()
	s, _, alpha, w := behindLine(t, id)
	if id == programs.IDClaudeCode {
		for i := range s.agents.Sessions {
			if s.agents.Sessions[i].ID == "w1" {
				s.agents.Sessions[i].State = claudecode.StateNeedsYou
			}
		}
	} else {
		markNeeds(s, w.Key)
	}
	for _, r := range s.agentRowsWith(false) {
		if r.Key == w.Key {
			w = r
		}
	}
	if !w.NeedsYou() || hasRow(s, w.Key) {
		t.Fatalf("%s: needs you %v, listed %v", id, w.NeedsYou(), hasRow(s, w.Key))
	}
	return s, alpha.ID, w
}

func TestAHeadingSaysSoWhenAWorkerBehindAClosedLineNeedsYou(t *testing.T) {
	for _, k := range programs.All() {
		s, project, w := needsBehindLine(t, k.ID)
		for _, folded := range []bool{false, true} {
			s.setFolded(project, folded)
			head := findRow(t, s, "head:"+project)
			if want := " · needs you"; !head.Warn || len(head.ShortSummary) < len(want) || head.ShortSummary[len(head.ShortSummary)-len(want):] != want {
				t.Errorf("%s, folded %v: the heading says %q, warn %v", k.ID, folded, head.ShortSummary, head.Warn)
			}
		}
		if rows := s.NeedsYouRows(); len(rows) != 1 || rows[0].Key != w.Key {
			t.Errorf("%s: %d rows need you", k.ID, len(rows))
		}
	}
}

func stopsAsking(s *State) {
	for i := range s.agents.Sessions {
		s.agents.Sessions[i].State = claudecode.StateIdle
	}
	for _, list := range [][]CodexPane{s.agents.CodexPanes, s.agents.OpenCodePanes, s.agents.BasicPanes} {
		for i := range list {
			list[i].State = CodexIdle
		}
	}
}

func TestTheCursorRestsOnAHiddenAgentThatNeedsYouAndGoesToItsLineOnceAnswered(t *testing.T) {
	for _, k := range programs.All() {
		s, project, w := needsBehindLine(t, k.ID)
		s.setFolded(project, false)
		s.SetCursorKey(w.Key)
		s.SettleCursor(false)
		cursorOn(t, s, w.Key, k.ID+", while it needs you:")
		if hasRow(s, w.Key) {
			t.Fatalf("%s: resting on it opened the workers line", k.ID)
		}
		stopsAsking(s)
		s.SettleCursor(false)
		line := arborWorkersKey("claude:boss")
		if k.IsClaudeCode() {
			line = arborWorkersKey("claude:spec1")
		}
		cursorOn(t, s, line, k.ID+", once answered:")
		if hasRow(s, w.Key) {
			t.Errorf("%s: the workers line opened by itself", k.ID)
		}
		if s.CursorJumped("w") == "" {
			t.Errorf("%s: a key aimed at the agent acts on its line at once", k.ID)
		}
	}
}

func TestFoldingTheProjectOfAHiddenAgentPutsTheCursorOnTheHeading(t *testing.T) {
	for _, k := range programs.All() {
		s, project, w := needsBehindLine(t, k.ID)
		s.SetCursorKey(w.Key)
		s.setFolded(project, true)
		s.SettleCursor(false)
		cursorOn(t, s, "head:"+project, k.ID)
	}
}

func TestDeletingAHiddenAgentHandsTheCursorToItsNeighbour(t *testing.T) {
	s, project, w := needsBehindLine(t, programs.IDClaudeCode)
	s.SetCursorKey(w.Key)
	s.RowDeleted(project, "", w.Key, "w1")
	s.SettleCursor(false)
	cursorOn(t, s, "claude:spec2", "after the delete")
}

func TestTheCursorGoesToRecentWhenAHiddenAgentHasEnded(t *testing.T) {
	for _, k := range programs.All() {
		s, project, w := needsBehindLine(t, k.ID)
		tr := s.treeOf(project)
		n, err := tr.AddAgentNode(tree.RootID, w.Name, tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.AgentRuntime, n.Process.TmuxSession, n.LiveKey, n.ClaudeID = k.Runtime, w.TmuxName, w.Key, w.Key
		s.SetCursorKey(w.Key)
		s.SettleCursor(false)
		cursorOn(t, s, w.Key, k.ID+", while it needs you:")
		s.agents.Sessions = slices.DeleteFunc(slices.Clone(s.agents.Sessions), func(x claudecode.Session) bool { return programs.ClaudeKey(x.ID) == w.Key })
		gone := func(p CodexPane) bool { return p.Name == w.Name }
		s.agents.CodexPanes = slices.DeleteFunc(s.agents.CodexPanes, gone)
		s.agents.OpenCodePanes = slices.DeleteFunc(s.agents.OpenCodePanes, gone)
		s.agents.BasicPanes = slices.DeleteFunc(s.agents.BasicPanes, gone)
		n.Status, n.EndedByYou = tree.StatusKilled, true
		s.history.Today = []workspace.HistoryRecord{{Name: w.Name, ProjectID: project, Ended: s.HistoryNow(), HowItEnded: workspace.EndedVanished}}
		s.SettleCursor(false)
		cursorOn(t, s, "head:"+RecentKey, k.ID+", ended:")
	}
}
