package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestASearchResultShowsItsProgramMark(t *testing.T) {
	SetProgramLetters(false)
	ApplyTheme(ArborPalette)
	k := programs.ByID(programs.IDCodex)
	badge := ProgramBadge{ID: k.ID, Mark: k.Mark, Letter: k.Letter}
	rows := []SearchRow{
		{Project: "garden", Agent: "planner", When: "now", Who: "you", Text: "x", Program: badge},
		{Project: "a-much-longer-project-name", Agent: "a-reviewer-with-a-long-name", When: "3 hours ago", Who: "agent", Text: "x", Program: badge},
	}
	for _, w := range []int{80, 60, 44, 30, 12} {
		col := -1
		for _, r := range rows {
			line := ansi.Strip(searchRowLines(r, w, false)[0])
			if ansi.StringWidth(line) != w {
				t.Errorf("width %d: line is %d wide: %q", w, ansi.StringWidth(line), line)
			}
			if !strings.HasSuffix(line, " ") {
				t.Errorf("width %d: the line touches the right border: %q", w, line)
			}
			at := strings.Index(line, k.Mark)
			if at < 0 {
				t.Errorf("width %d: no %s in %q", w, k.Mark, line)
				continue
			}
			at = ansi.StringWidth(line[:at])
			if col >= 0 && at != col {
				t.Errorf("width %d: the mark moves from column %d to %d", w, col, at)
			}
			col = at
		}
	}
	r := rows[0]
	r.Program = ProgramBadge{}
	if line := ansi.Strip(searchRowLines(r, 80, false)[0]); strings.Contains(line, k.Mark) {
		t.Errorf("a row of no known program shows a mark: %q", line)
	}
}

func TestAPipelineAgentShowsItsProgramMarkAndNickname(t *testing.T) {
	SetProgramLetters(false)
	got := pipeAgentName(pipeline.Agent{Name: "planner", Program: programs.IDClaudeCode, Model: "claude-opus-5-5"})
	if got != "planner ✻ opus" {
		t.Errorf("got %q", got)
	}
	if got := pipeAgentName(pipeline.Agent{Name: "planner"}); got != "planner" {
		t.Errorf("no program: %q", got)
	}
	SetProgramLetters(true)
	t.Cleanup(func() { SetProgramLetters(false) })
	if got := pipeAgentName(pipeline.Agent{Name: "planner", Program: programs.IDGrok}); got != "planner G" {
		t.Errorf("letters: %q", got)
	}
}
