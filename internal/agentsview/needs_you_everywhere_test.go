package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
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

func TestTheCursorRestsOnAHiddenAgentThatNeedsYouAndFollowsItOnceAnswered(t *testing.T) {
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		s, project, w := needsBehindLine(t, k.ID)
		s.setFolded(project, false)
		s.SetCursorKey(w.Key)
		cursorOn(t, s, w.Key, k.ID+", while it needs you:")
		if hasRow(s, w.Key) {
			t.Fatalf("%s: resting on it opened the workers line", k.ID)
		}
		for _, list := range [][]CodexPane{s.agents.CodexPanes, s.agents.OpenCodePanes, s.agents.BasicPanes} {
			for i := range list {
				list[i].State = CodexIdle
			}
		}
		cursorOn(t, s, w.Key, k.ID+", once answered:")
		if !hasRow(s, w.Key) {
			t.Errorf("%s: the cursor is on a row nobody can see", k.ID)
		}
	}
}
