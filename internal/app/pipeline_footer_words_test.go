package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/ui"
)

func footerScene(t *testing.T) *Model {
	t.Helper()
	m := flowTeamScene(t).m
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	m.View()
	flowTeamBox(t, m, "sleepy")
	return m
}

func TestPipelineFooterWordsSayWhatHappens(t *testing.T) {
	m := footerScene(t)
	b := bottomLine(m)
	for _, want := range []string{"e save picture", "s swap places", "d done list", "h l go left right", "j k next box"} {
		if !strings.Contains(b, want) {
			t.Errorf("no %q on %q", want, b)
		}
	}
	for _, part := range strings.Split(b, "   ") {
		switch strings.TrimSpace(part) {
		case "e picture", "h l step", "d done", "↵ agent", "Tab arrow", "j k move", "[ ] project":
			t.Errorf("the old words %q are still on %q", part, b)
		}
	}
	press(m, "d")
	if b := bottomLine(m); !strings.Contains(b, ". mark all as seen now") || !strings.Contains(b, "back to the diagram") || strings.Contains(b, "looked now") {
		t.Errorf("the DONE list's bottom line: %q", b)
	}
}

func TestPipelineExportSaysWhereOnOneLine(t *testing.T) {
	for _, w := range []int{80, 120} {
		for _, titles := range []bool{true, false} {
			m := pipeScene(t).m
			if !titles {
				m.inbox.PRs.PRs = nil
			}
			m.Update(tea.WindowSizeMsg{Width: w, Height: 40})
			m.View()
			press(m, "e")
			if !strings.Contains(m.notice, ".svg") || !strings.Contains(m.notice, "exports/") {
				t.Fatalf("%d columns, titles %v: the notice does not say where the files went: %q", w, titles, m.notice)
			}
			if lines := ui.WrapNote(m.notice, w, 3); len(lines) != 1 {
				t.Errorf("%d columns, titles %v: the notice takes %d lines: %q", w, titles, len(lines), lines)
			}
		}
	}
}
