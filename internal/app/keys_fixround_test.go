package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestTheShownAgentsLetterSaysHowToComeBack(t *testing.T) {
	g := showOneBeside(t)
	m := g.m
	row, ok := m.agents.CursorRow()
	if !ok {
		t.Fatal("no cursor row")
	}
	letter := m.agents.LabelOf(row.Key)
	if letter == "" {
		t.Fatalf("%s has no letter", row.Name)
	}
	m.notice = ""
	g.side.calls = nil
	for _, k := range letter {
		pressDrawn(m, string(k))
	}
	if !strings.Contains(strings.Join(g.side.calls, " "), "focus") {
		t.Fatalf("%s on the shown agent did not move the keys into it: %v", letter, g.side.calls)
	}
	if !strings.HasSuffix(m.notice, listBackSuffix) {
		t.Errorf("%s moved the keys into the agent, but the footer says %q", letter, m.notice)
	}
}

func TestTheLettersLineKeepsItsKeysTogether(t *testing.T) {
	for _, w := range []int{80, 120} {
		sc := oneScene(t, w, 30)
		m := sc.m
		m.View()
		screen := ansi.Strip(ui.RenderHelp(m.helpFor(), w, 400))
		found := false
		for _, l := range strings.Split(screen, "\n") {
			f := strings.Fields(strings.Trim(strings.TrimSpace(l), "│"))
			if len(f) > 0 && f[0] == "OF" {
				t.Errorf("width %d: OF sits alone on its line: %q", w, l)
			}
			if strings.Contains(l, " OF ") && strings.Contains(l, "F J") {
				found = true
			}
		}
		if !found {
			t.Errorf("width %d: the letters' keys are not on one line:\n%s", w, screen)
		}
	}
}
