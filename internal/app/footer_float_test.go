package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestAYesNoQuestionFloatsOverTheListInsteadOfShrinkingIt(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	selectAgent(t, m, "spec")
	colon(m, "close")
	if m.closing.phase != closeConfirm {
		t.Fatalf("no question: %q", m.notice)
	}
	m.notice = ""
	bottom := m.oneBottom(0)
	rows := strings.Count(bottom, "\n")
	if rows == 0 {
		t.Fatalf("the question fits one row, so nothing was tested: %q", ansi.Strip(bottom))
	}
	if m.floatRows != rows {
		t.Errorf("%d of the question's rows float over the list, want %d", m.floatRows, rows)
	}
	screen := strings.Split(ansi.Strip(m.View()), "\n")
	if len(screen) != 24 {
		t.Errorf("%d rows", len(screen))
	}
}

func TestTheCloseWaitLineIsReadableInWholeAndFloats(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	m := r.m
	for _, w := range []int{80, 120} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		m.notice = ""
		bottom := ansi.Strip(m.oneBottom(0))
		if strings.Contains(bottom, "…") {
			t.Errorf("%d wide: the wait line is cut:\n%s", w, bottom)
		}
		if got := strings.Join(strings.Fields(bottom), " "); !strings.Contains(got, "Esc or :close off cancels") {
			t.Errorf("%d wide: the way to cancel cannot be read:\n%s", w, bottom)
		}
		if m.floatRows != strings.Count(bottom, "\n") {
			t.Errorf("%d wide: %d rows float of %d", w, m.floatRows, strings.Count(bottom, "\n"))
		}
	}
}
