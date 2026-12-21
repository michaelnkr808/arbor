package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheNameQuestionOpensAsABoxInPlaceOfThePicker(t *testing.T) {
	e := newDeskEnv(t)
	pressC(e.m)
	e.m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	e.m.agents.Inner().Picker.Cursor = 0
	press(e.m, "enter")
	e.m.agents.Inner().Prompt.Input.SetValue("sunny-oak")
	screen := ansi.Strip(e.m.View())
	for _, want := range []string{"Name the agent", "Name: sunny-oak", "↵ new worktree", "^F project folder", "Esc cancel"} {
		if !strings.Contains(screen, want) {
			t.Errorf("%q is missing:\n%s", want, screen)
		}
	}
	rows := strings.Split(screen, "\n")
	if last := strings.TrimSpace(rows[len(rows)-1]); strings.Contains(last, "Name") {
		t.Errorf("the question is also on the bottom row: %q", last)
	}
}

func TestTheOpenCodeNameQuestionNamesTheSameChoicesAsOtherPrograms(t *testing.T) {
	e := ocNameAt(t, 120, 40)
	screen := ansi.Strip(e.m.View())
	for _, want := range []string{"Name the agent", "Name: typed1", "↵ new worktree", "^F project folder", ocSquashSpaced(programs.ByID(programs.IDOpenCode).Warning)} {
		if !strings.Contains(strings.Join(strings.Fields(screen), " "), want) && !strings.Contains(screen, want) {
			t.Errorf("%q is missing:\n%s", want, screen)
		}
	}
	if !e.m.nameWarnShown {
		t.Error("the warning is on the screen but not counted as read")
	}
}

func TestALongNoticeDoesNotShrinkTheList(t *testing.T) {
	e := newDeskEnv(t)
	e.m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	e.m.notice = "short"
	short := strings.Split(ansi.Strip(e.m.View()), "\n")
	long := "Could not restore the agent because its folder is gone, so nothing was started and nothing was changed on disk, try again after the folder is back"
	e.m.notice = long
	got := strings.Split(ansi.Strip(e.m.View()), "\n")
	if len(got) != len(short) {
		t.Fatalf("%d rows, was %d", len(got), len(short))
	}
	floated := strings.Count(e.m.oneBottom(0), "\n")
	for i := 0; i < len(got)-1-floated-1; i++ {
		if got[i] != short[i] {
			t.Errorf("row %d changed: %q became %q", i, short[i], got[i])
		}
	}
	if floated == 0 {
		t.Fatal("the notice fits on one row, so nothing was tested")
	}
	if tail := strings.Join(strings.Fields(strings.Join(got[len(got)-1-floated:], " ")), " "); !strings.Contains(tail, "try again after the folder is back") {
		t.Errorf("the end of the notice is not readable: %q", tail)
	}
}

func ocSquashSpaced(s string) string { return strings.Join(strings.Fields(s), " ") }
