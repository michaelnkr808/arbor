package app

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestAWarningOutsideTheBoxIsNotCountedAsShown(t *testing.T) {
	e := ocNameAt(t, 80, 24)
	e.m.View()
	if !e.m.nameWarnShown {
		t.Fatal("the warning is in the box at 80x24 but not counted")
	}
	e.m.Update(tea.WindowSizeMsg{Width: 80, Height: 4})
	e.m.notice = e.m.agents.NameQuestionWarning()
	e.m.View()
	if e.m.nameWarnShown {
		t.Error("the sentence sat in the notice, outside the box's own rows, and counted")
	}
	e.m.agents.Inner().Prompt.Input.SetValue("oc")
	if cmd := pressCmd(e.m, "ctrl+f"); cmd != nil || e.m.notice != nameWarningCut {
		t.Errorf("cmd %v notice %q", cmd != nil, e.m.notice)
	}
}
