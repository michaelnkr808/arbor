package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

func TestALetterTypedRightBehindAnotherStaysInAnOpenCodeName(t *testing.T) {
	e, _ := ocNameQuestion(t, 80, 24)
	e.m.letterHold = true
	for _, k := range []tea.KeyMsg{keyMsg("a"), keyMsg("b"), keyMsg("c"), {Type: tea.KeyBackspace}, keyMsg("d"), burst("ef")} {
		e.m.Update(k)
		e.m.View()
	}
	if got := e.m.agents.Inner().Prompt.Input.Value(); got != "abdef" {
		t.Errorf("the name box holds %q, want %q (notice %q)", got, "abdef", e.m.notice)
	}
}

func TestEnterRightBehindAnOpenCodeNameKeepsTheNameAndStartsNothing(t *testing.T) {
	for _, last := range []tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyCtrlF}} {
		e, now := ocNameQuestion(t, 80, 24)
		e.m.letterHold = true
		*now = now.Add(common.BurstGap)
		keyIn(e.m, keyMsg("a"))
		keyIn(e.m, keyMsg("b"))
		if cmd := keyIn(e.m, last); cmd != nil {
			feed(e.m, cmd)
		}
		if p := e.m.agents.Inner().Prompt; p.Stage != agentsview.StageAgentName || p.Input.Value() != "ab" || len(e.tmuxCallsNamed(t, "new-session")) != 0 {
			t.Errorf("%s: stage %v, box %q", last.String(), p.Stage, p.Input.Value())
		}
		if !strings.Contains(e.m.notice, "Press it again") {
			t.Errorf("%s: notice %q", last.String(), e.m.notice)
		}
		*now = now.Add(common.BurstGap)
		if cmd := keyIn(e.m, last); cmd == nil || e.m.agents.Inner().Prompt.Stage == agentsview.StageAgentName {
			t.Errorf("%s by itself did not start: %q", last.String(), e.m.notice)
		}
	}
}
