package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func oneSpaced(s string) string { return strings.Join(strings.Fields(s), " ") }

func wholeQuestionBeside(t *testing.T, m *Model) {
	t.Helper()
	m.Update(tea.WindowSizeMsg{Width: ui.OneMinListWidth, Height: 24})
	m.notice = ""
	shown := bottomLine(m)
	if !m.tv.StopPending() {
		t.Fatalf("no question is open: %q", shown)
	}
	if want := oneSpaced(ui.ShortPaths(m.tv.StopPrompt())); !strings.Contains(oneSpaced(shown), want) {
		t.Errorf("the question is cut beside an agent:\n%s\nwant\n%s", shown, want)
	}
	if rows := strings.Split(m.View(), "\n"); len(rows) != 24 {
		t.Errorf("%d rows drawn in a window of 24", len(rows))
	}
}

func TestTheWholeDeleteQuestionIsReadableBesideAnAgentForEveryProgram(t *testing.T) {
	for _, k := range programs.All() {
		if ok, _ := k.May(programs.Delete); !ok || k.IsClaudeCode() {
			continue
		}
		t.Run(k.Runtime, func(t *testing.T) {
			e, _ := worktreeRowOf(t, k)
			press(e.m, "d")
			wholeQuestionBeside(t, e.m)
		})
	}
	t.Run("claude", func(t *testing.T) {
		s := newFoldScene(t, false, false, true)
		s.m.View()
		s.key("d")
		wholeQuestionBeside(t, s.m)
	})
}

func TestTheDeleteQuestionIsReadableUnderANoticeBesideAnAgent(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	s.m.View()
	s.key("d")
	s.m.Update(tea.WindowSizeMsg{Width: ui.OneMinListWidth, Height: 24})
	s.m.notice = "Saved"
	if shown, want := oneSpaced(bottomLine(s.m)), oneSpaced(ui.ShortPaths(s.m.tv.StopPrompt())); !strings.Contains(shown, want) || !strings.Contains(shown, "Saved") {
		t.Errorf("the question is cut under a notice: %q, want %q", shown, want)
	}
}
