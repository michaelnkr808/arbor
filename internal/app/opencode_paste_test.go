package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

func ocNameQuestion(t *testing.T, w, h int) (*deskEnv, *time.Time) {
	t.Helper()
	e := ocDesk(t, w, h)
	now := time.Unix(1_700_000_000, 0)
	e.m.one.now = func() time.Time { return now }
	ocPickerOnOpenCode(t, e, false)
	pressCmd(e.m, "enter")
	if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
		t.Fatalf("no name question: %q", e.m.notice)
	}
	e.m.agents.Inner().Prompt.Input.SetValue("")
	e.m.View()
	return e, &now
}

func keyIn(m *Model, k tea.KeyMsg) tea.Cmd {
	_, cmd := m.Update(k)
	if m.burstGroup.on {
		_, flushed := m.Update(burstFlushMsg{seq: m.burstGroup.seq})
		cmd = tea.Batch(cmd, flushed)
	}
	m.View()
	return cmd
}

func refusedAsPaste(t *testing.T, e *deskEnv, what string, cmd tea.Cmd) {
	t.Helper()
	if cmd != nil {
		feed(e.m, cmd)
	}
	if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName || !strings.Contains(e.m.notice, "came in a paste") || len(e.tmuxCallsNamed(t, "new-session")) != 0 {
		t.Errorf("%s: stage %v notice %q sessions %d", what, e.m.agents.Inner().Prompt.Stage, e.m.notice, len(e.tmuxCallsNamed(t, "new-session")))
	}
}

func TestAPastedNameAndEnterLeaveTheNameQuestionOpen(t *testing.T) {
	for _, last := range []tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyCtrlF}} {
		e, now := ocNameQuestion(t, 80, 24)
		keyIn(e.m, burst("ocpaste"))
		cmd := keyIn(e.m, last)
		refusedAsPaste(t, e, last.String(), cmd)
		if got := e.m.agents.Inner().Prompt.Input.Value(); got != "ocpaste" {
			t.Errorf("the pasted name is %q", got)
		}
		*now = now.Add(common.BurstGap)
		if cmd := keyIn(e.m, last); cmd == nil || e.m.agents.Inner().Prompt.Stage == agentsview.StageAgentName {
			t.Errorf("%s typed after the paste ended did not start: %q", last.String(), e.m.notice)
		}
	}
}

func TestAPastedEnterAloneStartsNothing(t *testing.T) {
	e, _ := ocNameQuestion(t, 80, 24)
	e.m.agents.Inner().Prompt.Input.SetValue("oc")
	cmd := keyIn(e.m, tea.KeyMsg{Type: tea.KeyEnter, Paste: true})
	if cmd != nil {
		feed(e.m, cmd)
	}
	if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName || len(e.tmuxCallsNamed(t, "new-session")) != 0 {
		t.Errorf("a pasted Enter: stage %v notice %q", e.m.agents.Inner().Prompt.Stage, e.m.notice)
	}
}

func TestAKeyRightBehindAPasteIsPartOfIt(t *testing.T) {
	e, now := ocNameQuestion(t, 80, 24)
	keyIn(e.m, burst("oc"))
	*now = now.Add(common.BurstGap / 2)
	keyIn(e.m, keyMsg("x"))
	*now = now.Add(common.BurstGap / 2)
	refusedAsPaste(t, e, "enter", keyIn(e.m, tea.KeyMsg{Type: tea.KeyEnter}))
}

func TestAPasteThatWalksThePickerToTheNameAndEnterStartsNothing(t *testing.T) {
	e := ocDesk(t, 80, 24)
	ocPickerOnOpenCode(t, e, false)
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	now := time.Unix(1_700_000_000, 0)
	e.m.one.now = func() time.Time { return now }
	e.m.View()
	for _, k := range []tea.KeyMsg{enter, burst("oc"), enter} {
		e.m.Update(k)
		e.m.View()
	}
	if e.m.burstGroup.on {
		e.m.Update(burstFlushMsg{seq: e.m.burstGroup.seq})
	}
	e.m.View()
	if len(e.tmuxCallsNamed(t, "new-session")) != 0 || e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName || !strings.Contains(e.m.notice, "came in a paste") {
		t.Errorf("stage %v notice %q", e.m.agents.Inner().Prompt.Stage, e.m.notice)
	}
}
