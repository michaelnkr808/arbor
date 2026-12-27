package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func behindLine(t *testing.T, id string) (*State, *fakeHost, workspace.Project, Row) {
	t.Helper()
	s, h, alpha := underLeadState(t, "boss")
	name := "x-" + id
	if id == programs.IDClaudeCode {
		name = "w1"
	} else if err := h.ws.AddWorker(alpha.ID, name, "boss"); err != nil {
		t.Fatal(err)
	}
	s.reloadProjectInMemory(alpha.ID)
	for _, r := range s.agentRowsWith(false) {
		if r.Name == name {
			return s, h, alpha, r
		}
	}
	t.Fatalf("no row of %s", name)
	return nil, nil, alpha, Row{}
}

func asks(s *State, keys ...string) {
	s.agents.Tokens = map[string]tokens.Figure{}
	for _, k := range keys {
		s.agents.Tokens[k] = tokens.Figure{Tokens: 1000, Asked: true}
	}
}

func markNeeds(s *State, key string) {
	for _, list := range [][]CodexPane{s.agents.CodexPanes, s.agents.OpenCodePanes, s.agents.BasicPanes} {
		for i := range list {
			if programs.ByRuntime(list[i].Runtime).RowKey(list[i].Name) == key {
				list[i].State = CodexNeedsYou
			}
		}
	}
}

func TestWGoesRoundThroughAWorkerBehindAClosedLineOnEveryProgram(t *testing.T) {
	for _, k := range programs.All() {
		for _, folded := range []bool{false, true} {
			s, h, alpha, w := behindLine(t, k.ID)
			if hasRow(s, w.Key) {
				t.Fatalf("%s: the line is not closed", k.ID)
			}
			asks(s, "claude:aplain", w.Key, "claude:spec2")
			if k.ID != programs.IDClaudeCode {
				markNeeds(s, w.Key)
			}
			s.setFolded(alpha.ID, folded)
			var want []string
			for _, r := range s.nextUpRows() {
				want = append(want, r.Key)
			}
			if len(want) != 3 || !strings.Contains(strings.Join(want, " "), w.Key) {
				t.Fatalf("%s: W would visit %q", k.ID, want)
			}
			s.agents.CursorKey = "head:" + alpha.ID
			for i := range 7 {
				s.NextUp()
				if r, ok := s.CursorRow(); !ok || r.Key != want[i%3] {
					t.Fatalf("%s, folded %v, press %d: on %q (%v), want %s, notice %q", k.ID, folded, i+1, r.Key, ok, want[i%3], h.notice)
				}
			}
		}
	}
}

func TestWReachesAWorkerWhoseOwnWorkerNeedsYou(t *testing.T) {
	s, _, alpha, w := behindLine(t, programs.IDClaudeCode)
	s.agents.Crews["w1"] = crew.Lead{Workers: []crew.Worker{worker("c9", "pick color", true, blockedReport("r9", "which color?"))}}
	s.setFolded(alpha.ID, true)
	s.NextUp()
	cursorOn(t, s, w.Key, "after W")
	if !s.PointAtPipelineAgent("worker:w1:c9", w.Key) {
		t.Error("the worker's own worker is not reached")
	}
	cursorOn(t, s, "worker:w1:c9", "after the jump")
}

func TestTheFlipKeyAndAFiledAgentLandBehindAClosedLine(t *testing.T) {
	for _, k := range programs.All() {
		s, _, alpha, w := behindLine(t, k.ID)
		s.agents.CursorKey = "claude:spec2"
		s.agents.Flip.Cur, s.agents.Flip.CurName = w.ident(), w.Name
		s.FlipBack()
		cursorOn(t, s, w.Key, k.ID+", flip:")

		s, _, alpha, w = behindLine(t, k.ID)
		s.agents.CursorKey = "claude:spec2"
		s.chooseFiling(&filingPicker{Key: w.Key, Tmux: w.TmuxName, Name: w.Name, Targets: []string{alpha.ID}}, 0)
		cursorOn(t, s, w.Key, k.ID+", filed:")
	}
}

func TestEnterOnAHeadingLandsOnTheWorkerThatNeedsYou(t *testing.T) {
	for _, k := range programs.All() {
		s, _, alpha, w := behindLine(t, k.ID)
		if k.ID == programs.IDClaudeCode {
			s.agents.Crews["w1"] = crew.Lead{Workers: []crew.Worker{worker("c9", "pick color", true, blockedReport("r9", "which color?"))}}
		} else {
			markNeeds(s, w.Key)
		}
		s.setFolded(alpha.ID, true)
		s.agents.CursorKey = "head:" + alpha.ID
		row, _ := s.CursorRow()
		s.agentsEnterHeading(row)
		cursorOn(t, s, w.Key, k.ID+", Enter on the heading:")
	}
}
