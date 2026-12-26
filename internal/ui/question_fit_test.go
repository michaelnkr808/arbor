package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTheHiddenSubjectLineIsOneRow(t *testing.T) {
	d := ClaudeDetail{Name: "oak", Project: "p", State: "needs you", Slim: true, AnswerOptions: 3, AnswerSubject: 1,
		Answer: []string{strings.Repeat("touch a-long-file-name ", 9), "", "Options (A answers):", "  1  Yes", "  2  No"}}
	lines := strings.Split(RenderClaudeDetail(d, 30, 9), "\n")
	if len(lines) < 6 || !strings.HasPrefix(lines[2], "… what it asks about is") || lines[3] != "Options (A answers):" || lines[5] != "  2  No" {
		t.Errorf("%q", lines)
	}
}

func TestAWaitingQuestionUsesTheWholePane(t *testing.T) {
	question := []string{"Bash command", "│ touch a", "Do you want to proceed?", "", "Options (A answers):", "  1  Yes", "  2  No"}
	s := OneScreen{Width: 100, Height: 14, ListWidth: 40, Title: "arbor", WaitingTitle: "asks · oak"}
	var asked, panel [2]int
	s.Waiting = func(width, height int) []string {
		asked = [2]int{width, height}
		return question
	}
	out := strings.Split(ansi.Strip(RenderOneScreen(s)), "\n")
	if !strings.Contains(out[2], "Bash command") || strings.Contains(out[1], "Bash command") {
		t.Errorf("no blank line above a question with room to spare:\n%s", strings.Join(out, "\n"))
	}
	s.Panel = func(width, height int) string {
		panel = [2]int{width - 1, height}
		return ""
	}
	RenderOneScreen(s)
	if asked != panel {
		t.Errorf("the preview fits the question in %v, the panel after A in %v", asked, panel)
	}
	s.Panel = nil
	s.Waiting = func(_, height int) []string {
		return append(make([]string, height-1), "the last line")
	}
	if got := ansi.Strip(RenderOneScreen(s)); !strings.Contains(got, "the last line") {
		t.Errorf("the last line of a full pane is cut:\n%s", got)
	}
}
