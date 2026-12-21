package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestProjectBoxNamesEachProgramItSends(t *testing.T) {
	cases := []struct {
		name  string
		progs []string
		want  string
	}{
		{"Antigravity only", []string{"agy", "agy"}, "Antigravity gets one line (breaks become spaces)"},
		{"Codex only", []string{tmuxdesk.ProgramCodex}, "Codex gets one line (breaks become spaces)"},
		{"Codex and Antigravity", []string{tmuxdesk.ProgramCodex, "agy"}, "Codex and Antigravity get one line (breaks become spaces)"},
		{"Claude and Antigravity", []string{tmuxdesk.ProgramClaude, "agy"}, "Ctrl+J or Alt+Enter: new line (Antigravity agents get one line)"},
	}
	for _, c := range cases {
		picks := make([]projectPick, 0, len(c.progs))
		for _, p := range c.progs {
			picks = append(picks, projectPick{t: answerTarget{Program: p}})
		}
		program, others, mixed := projectKinds(picks)
		s, _, _, _ := newState(t)
		pr := &s.agents.Answer.Project
		pr.count, pr.name, pr.others, pr.mixed = len(picks), "proj", others, mixed
		s.agents.Answer.Reply = replyBox{Open: true, Project: "p", Limit: 100, Who: answerTarget{Program: program}}
		if lines := s.ProjectReplyLines(80); len(lines) < 2 || lines[1] != c.want {
			t.Errorf("%s: got %q, want %q", c.name, lines, c.want)
		}
	}
}
