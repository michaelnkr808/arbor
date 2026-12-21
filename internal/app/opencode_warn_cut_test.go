package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTheWarningCheckReadsTheScreenAsTheWindowCutsIt(t *testing.T) {
	sizes := [][2]int{{80, 1}, {80, 2}, {80, 3}, {80, 4}, {40, 4}, {12, 24}, {20, 6}, {30, 5}, {60, 3}}
	for _, size := range sizes {
		e, _ := ocNameQuestion(t, 80, 24)
		e.m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		drawn := onWindow(e.m.View(), size[0], size[1])
		if n := len(strings.Split(drawn, "\n")); n > size[1] {
			t.Fatalf("%v: %d rows", size, n)
		}
		whole := strings.Contains(ocSquash(drawn), ocSquash(e.m.agents.NameQuestionWarning()))
		e.m.agents.Inner().Prompt.Input.SetValue("oc")
		cmd := pressCmd(e.m, "ctrl+f")
		started := cmd != nil && e.m.notice != nameWarningCut
		if started != whole {
			t.Errorf("%v: started %v, whole sentence drawn %v (notice %q):\n%s", size, started, whole, e.m.notice, drawn)
		}
	}
}

func TestAnOldDrawThatShowedTheWarningNeverCountsForANewOne(t *testing.T) {
	e, _ := ocNameQuestion(t, 80, 24)
	if !e.m.nameWarnShown {
		t.Fatal("the warning was not seen at 80x24")
	}
	e.m.Update(tea.WindowSizeMsg{Width: 80, Height: 1})
	e.m.View()
	e.m.agents.Inner().Prompt.Input.SetValue("oc")
	if cmd := pressCmd(e.m, "ctrl+f"); cmd != nil || e.m.notice != nameWarningCut {
		t.Errorf("cmd %v notice %q", cmd != nil, e.m.notice)
	}
}
