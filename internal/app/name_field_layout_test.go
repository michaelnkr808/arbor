package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func nameQuestionOf(t *testing.T, kind string) *deskEnv {
	t.Helper()
	var e *deskEnv
	switch kind {
	case "opencode":
		e = ocDesk(t, 80, 24)
		ocPickerOnOpenCode(t, e, false)
	case "codex":
		e = codexRoleEnv(t)
		e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\n---\nYou are Cx.\n")
		pressC(e.m)
		openMore(e.m)
		if note := menuPick(t, e.m, "Identity", "Cx"); note != "" {
			t.Fatalf("Cx: %s", note)
		}
	default:
		e = newDeskEnv(t)
		pressC(e.m)
	}
	e.m.agents.Inner().Picker.Cursor = 0
	pressCmd(e.m, "enter")
	if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
		t.Fatalf("%s: no name question: %q", kind, e.m.notice)
	}
	e.m.agents.Inner().Prompt.Input.SetValue("")
	return e
}

func nameEndAndCursorShown(m *Model) (string, bool) {
	rows := strings.Split(ansi.Strip(onWindow(m.View(), m.width, m.height)), "\n")
	line := rows[len(rows)-1]
	for _, r := range rows {
		if strings.Contains(r, "Name: ") {
			line = r
		}
	}
	last := []rune(line)
	end := strings.Index(string(last), "end9")
	if end < 0 {
		return string(last), false
	}
	return string(last), len([]rune(string(last)[:end]))+4 < m.width && len(last) <= m.width
}

func TestEveryNameQuestionKeepsTheNameEndAndCursorOnScreen(t *testing.T) {
	for _, kind := range []string{"claude", "codex", "opencode"} {
		for _, width := range []int{80, 60, 40, 30} {
			e := nameQuestionOf(t, kind)
			e.m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
			e.m.View()
			typeText(e.m, ocLongName)
			if row, ok := nameEndAndCursorShown(e.m); !ok {
				t.Errorf("%s at %d: the name's end or the cursor is off screen: %q", kind, width, row)
			}
		}
	}
}

func TestANameQuestionNarrowedWhileTypingKeepsTheNameEndAndCursor(t *testing.T) {
	for _, kind := range []string{"claude", "codex", "opencode"} {
		e := nameQuestionOf(t, kind)
		e.m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
		e.m.View()
		typeText(e.m, ocLongName[:20])
		e.m.Update(tea.WindowSizeMsg{Width: 30, Height: 24})
		e.m.View()
		typeText(e.m, ocLongName[20:])
		if row, ok := nameEndAndCursorShown(e.m); !ok {
			t.Errorf("%s: the name's end or the cursor is off screen: %q", kind, row)
		}
	}
}
