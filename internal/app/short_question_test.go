package app

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAShortScreenNeverOffersANumberItRefuses(t *testing.T) {
	e, name := askScene(t, programs.ByID(programs.IDGrok), gkScreen(t, "approval-command-captured-130x42"))
	e.pollAndSettle(t)
	for _, inbox := range []bool{false, true} {
		feed(e.m, goView(e.m, common.ViewAgents))
		e.m.agents.PointAgentsAt(programs.ByID(programs.IDGrok).RowKey(name))
		if inbox {
			e.key("tab")
		}
		feed(e.m, e.m.agentsAfterKey())
		took, refused := false, false
		for height := 8; height <= 30; height++ {
			where := fmt.Sprintf("inbox %v, %d rows", inbox, height)
			oneOnAt(e.m, 140, height)
			settledScreen(e.m)
			before := screenOf(e.m)
			e.key("A")
			if !e.m.agents.AnswerModeOn() {
				t.Fatalf("%s: A opened nothing; notice %q\n%s", where, e.m.notice, before)
			}
			after := screenOf(e.m)
			noRoom := strings.Contains(after, "No room to show")
			if strings.Contains(before, "No room to show") != noRoom {
				t.Errorf("%s: before A:\n%s\nafter:\n%s", where, before, after)
			}
			if strings.Contains(after, "to answer, Esc to cancel") == noRoom {
				t.Errorf("%s: the bottom line is wrong:\n%s", where, after)
			}
			took, refused = took || !noRoom, refused || noRoom
			e.key("esc")
		}
		if !took || !refused {
			t.Errorf("inbox %v: room %v, no room %v", inbox, took, refused)
		}
	}
	oneOnAt(e.m, 140, 30)
	settledScreen(e.m)
	screenOf(e.m)
	e.key("A")
	if s := screenOf(e.m); !strings.Contains(s, "to answer, Esc to cancel") {
		t.Fatalf("a tall screen offers no number:\n%s", s)
	}
	e.m.Update(tea.WindowSizeMsg{Width: 140, Height: 9})
	if s := screenOf(e.m); strings.Contains(s, "to answer, Esc to cancel") {
		t.Errorf("a screen made short still offers the numbers:\n%s", s)
	}
}
