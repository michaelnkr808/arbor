package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const ocLongName = "a-long-agent-name-that-runs-well-past-forty-columns-end9"

func bottomRow(m *Model) string {
	rows := strings.Split(ansi.Strip(onWindow(m.View(), m.width, m.height)), "\n")
	for _, r := range rows {
		if strings.Contains(r, "Name: ") {
			return strings.TrimSpace(strings.Trim(strings.TrimSpace(r), "│"))
		}
	}
	return rows[len(rows)-1]
}

func TestTheNameFieldFollowsTheWindowAndScrolls(t *testing.T) {
	for _, typeFirst := range []bool{false, true} {
		e := ocNameAt(t, 80, 24)
		e.m.agents.Inner().Prompt.Input.SetValue("")
		if typeFirst {
			typeText(e.m, ocLongName)
		}
		e.m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
		e.m.View()
		if !typeFirst {
			typeText(e.m, ocLongName)
		}
		last := bottomRow(e.m)
		if !strings.Contains(last, "end9") || strings.HasSuffix(strings.TrimRight(last, " "), "…") || len([]rune(last)) > 40 {
			t.Errorf("typed first %v: the end of the name is off screen: %q", typeFirst, last)
		}
		if p := e.m.agents.Inner().Prompt.Input; p.Width != ui.NamePromptFieldWidth(40, p.Prompt) || p.Position() != len(ocLongName) {
			t.Errorf("typed first %v: width %d cursor %d", typeFirst, p.Width, p.Position())
		}
	}
}

func TestClaudeAndCodexNameRowsAreDrawnAsBefore(t *testing.T) {
	want := "Name: typed1"
	for _, codex := range []bool{false, true} {
		var e *deskEnv
		if codex {
			e = codexRoleEnv(t)
			e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\n---\nYou are Cx.\n")
			pressC(e.m)
			openMore(e.m)
			if note := menuPick(t, e.m, "Identity", "Cx"); note != "" {
				t.Fatalf("Cx: %s", note)
			}
		} else {
			e = newDeskEnv(t)
			pressC(e.m)
		}
		e.m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		e.m.agents.Inner().Picker.Cursor = 0
		press(e.m, "enter")
		if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
			t.Fatalf("codex %v: no name question: %q", codex, e.m.notice)
		}
		e.m.agents.Inner().Prompt.Input.SetValue("")
		typeText(e.m, "typed1")
		if got := strings.TrimSpace(bottomRow(e.m)); got != want {
			t.Errorf("codex %v: %q, want %q", codex, got, want)
		}
	}
}

func TestTheWarningCountsOnlyInTheQuestionsOwnRows(t *testing.T) {
	w := programs.ByID(programs.IDOpenCode).Warning
	screen := strings.Join([]string{" " + w, "list row", " Enter starts it in a new worktree", " Name: oc"}, "\n")
	if nameWarningIn(lastRows(screen, 2), w) {
		t.Error("the sentence outside the question's rows counted")
	}
	if !nameWarningIn(lastRows(screen, 4), w) {
		t.Error("the sentence in the question's rows did not count")
	}
	e := ocNameAt(t, 80, 24)
	e.m.View()
	if !e.m.nameWarnShown {
		t.Errorf("shown %v", e.m.nameWarnShown)
	}
}
