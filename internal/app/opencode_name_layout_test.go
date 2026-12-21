package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func ocNameAt(t *testing.T, w, h int) *deskEnv {
	t.Helper()
	e := ocDesk(t, 80, 24)
	ocPickerOnOpenCode(t, e, false)
	pressCmd(e.m, "enter")
	if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
		t.Fatalf("no name question: %q", e.m.notice)
	}
	e.m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	e.m.agents.Inner().Prompt.Input.SetValue("")
	typeText(e.m, "typed1")
	return e
}

func TestTheOpenCodeNameQuestionShowsTheWarningAboveTheField(t *testing.T) {
	warning := ocSquash(programs.ByID(programs.IDOpenCode).Warning)
	for _, size := range [][2]int{{80, 24}, {100, 30}, {60, 14}, {40, 10}, {80, 8}, {80, 5}, {80, 4}, {80, 3}, {80, 2}, {80, 1}, {40, 3}, {60, 2}} {
		e := ocNameAt(t, size[0], size[1])
		drawn := onWindow(e.m.View(), size[0], size[1])
		rows := strings.Split(ansi.Strip(drawn), "\n")
		if len(rows) > size[1] {
			t.Fatalf("%v: %d rows", size, len(rows))
		}
		last := rows[len(rows)-1]
		for _, r := range rows {
			if strings.Contains(r, "typed1") {
				last = r
			}
		}
		if !strings.Contains(last, "typed1") {
			t.Errorf("%v: the typed name is not on the bottom row %q:\n%s", size, last, strings.Join(rows, "\n"))
		}
		whole := strings.Contains(ocSquash(drawn), warning)
		if size[1] >= 10 && !whole {
			t.Errorf("%v: the warning is not whole:\n%s", size, strings.Join(rows, "\n"))
		}
		if whole && strings.Contains(ocSquash(last), "OpenCodedoesnotask") {
			t.Errorf("%v: the warning shares the field's row: %q", size, last)
		}
		cmd := pressCmd(e.m, "ctrl+f")
		started := cmd != nil && e.m.notice != nameWarningCut
		if started != whole {
			t.Errorf("%v: started %v, whole warning drawn %v (notice %q)", size, started, whole, e.m.notice)
		}
	}
}

func TestTheClaudeAndCodexNameQuestionsAreUnchanged(t *testing.T) {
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
			e.m.agents.Inner().Picker.Cursor = 0
			press(e.m, "enter")
		} else {
			e = newDeskEnv(t)
			pressC(e.m)
			e.m.agents.Inner().Picker.Cursor = 0
			press(e.m, "enter")
		}
		for _, size := range [][2]int{{80, 24}, {100, 30}} {
			e.m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			p := e.m.agents.Prompt()
			if p.Stage != agentsview.StageAgentName {
				t.Fatalf("codex %v: no name question: %q", codex, e.m.notice)
			}
			label := e.m.agents.AgentNameLabel()
			if label != "Name: " {
				t.Errorf("codex %v: label %q", codex, label)
			}
			if !strings.Contains(ansi.Strip(e.m.View()), "Name the agent") {
				t.Errorf("codex %v %v: no name box", codex, size)
			}
			if strings.Contains(ansi.Strip(e.m.View()), "does not ask") {
				t.Errorf("codex %v: a warning on a start that asks", codex)
			}
		}
	}
}

func TestTheProgramLineShowsTheProgramACodexIdentityStarts(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\n---\nYou are Cx.\n")
	pressC(e.m)
	openMore(e.m)
	if note := menuPick(t, e.m, "Identity", "Cx"); note != "" {
		t.Fatalf("Cx: %s", note)
	}
	if !strings.Contains(ansi.Strip(e.m.View()), "Program: Codex") {
		t.Errorf("the drawn picker:\n%s", ansi.Strip(e.m.View()))
	}
	var seen []string
	for i := 0; i < 3; i++ {
		pickerLine(t, e.m, "Program")
		seen = append(seen, pickerLabels(e.m)[e.m.agents.Inner().Picker.Cursor])
		pressCmd(e.m, "enter")
	}
	if got := strings.Join(seen, "|"); got != "Program: Codex|Program: OpenCode|Program: Codex" {
		t.Errorf("cycle %s", got)
	}
	pickerLine(t, e.m, "Program")
	if strings.Contains(ansi.Strip(e.m.View()), "Program: Claude Code") {
		t.Error("a Codex identity shows Claude Code")
	}
}
