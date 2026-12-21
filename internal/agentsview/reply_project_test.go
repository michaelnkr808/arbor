package agentsview

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

var projectLeftOutKinds = []string{
	"on another computer",
	"ended",
	"paused",
	"not running",
	"still starting",
	"being closed by another key",
	"that's one of your own terminals; Arbor only answers agents it found in tmux",
	"open beside Arbor",
	"it has a held message",
	"asking a question",
	"Arbor couldn't read its screen",
	"claude is not showing its input line",
	lowerFirst(openBesideNote),
	"nothing was typed: the pane is in copy mode (press q there)",
}

func balanced(s string) bool {
	depth := 0
	for _, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

func checkProjectQuestion(t *testing.T, s *State, width int, picks []string) {
	t.Helper()
	q := s.ProjectAskQuestion(width)
	if ansi.StringWidth(q) > width {
		t.Errorf("at %d columns the question is %d wide: %q", width, ansi.StringWidth(q), q)
	}
	if !balanced(q) {
		t.Errorf("at %d columns a bracket is left open: %q", width, q)
	}
	if !strings.HasSuffix(q, "? y/n") && !strings.HasSuffix(q, ". y/n") {
		t.Errorf("at %d columns the question does not end in y/n: %q", width, q)
	}
	for _, p := range picks {
		if !strings.Contains(q, p) {
			t.Errorf("at %d columns %s, who gets it, is not named: %q", width, p, q)
		}
	}
}

func TestProjectQuestionStaysWellFormedForEveryLeftOutKind(t *testing.T) {
	s, _, _, _ := newState(t)
	picks := []projectPick{{name: "agent-one"}, {name: "agent-two", hold: true}}
	all := []projectSkip{}
	for i, why := range projectLeftOutKinds {
		skip := projectSkip{name: "left-" + string(rune('a'+i)), why: why}
		all = append(all, skip)
		s.agents.Answer.Project.ask = &projectAsk{id: "p", name: "proj-with-a-longish-name", picks: picks, skips: []projectSkip{skip}}
		for _, width := range []int{80, 120} {
			checkProjectQuestion(t, s, width, []string{"agent-one", "agent-two"})
		}
	}
	s.agents.Answer.Project.ask = &projectAsk{id: "p", name: "proj-with-a-longish-name", picks: picks, skips: all}
	for _, width := range []int{80, 120} {
		checkProjectQuestion(t, s, width, []string{"agent-one", "agent-two"})
	}
}

func TestProjectDoneLineHasNoOpenBracket(t *testing.T) {
	run := &projectRun{name: "proj", total: len(projectLeftOutKinds)}
	for _, why := range projectLeftOutKinds {
		run.skips = append(run.skips, projectSkip{name: "x", why: why})
	}
	if line := projectDoneLine(run); !balanced(line) {
		t.Errorf("closing line %q", line)
	}
}

func TestProjectBoxSaysCodexAgentsGetOneLine(t *testing.T) {
	s, _, _, _ := newState(t)
	pr := &s.agents.Answer.Project
	pr.count, pr.name = 3, "proj"
	s.agents.Answer.Reply = replyBox{Open: true, Project: "p", Limit: 100, Who: answerTarget{Program: tmuxdesk.ProgramClaude}}
	pr.mixed = true
	if lines := s.ProjectReplyLines(80); len(lines) < 2 || lines[1] != "Ctrl+J or Alt+Enter: new line (Codex agents get one line)" {
		t.Errorf("mixed agents: %q", lines)
	}
	pr.mixed = false
	if lines := s.ProjectReplyLines(80); len(lines) < 2 || lines[1] != "Ctrl+J or Alt+Enter: new line" {
		t.Errorf("Claude agents only: %q", lines)
	}
	s.agents.Answer.Reply.Who.Program = tmuxdesk.ProgramCodex
	if lines := s.ProjectReplyLines(80); len(lines) < 2 || lines[1] != "Codex gets one line (breaks become spaces)" {
		t.Errorf("Codex agents only: %q", lines)
	}
}

func TestProjectBoxTitleFitsANarrowList(t *testing.T) {
	s, _, _, _ := newState(t)
	pr := &s.agents.Answer.Project
	pr.count, pr.name = 4, "a-project-with-a-long-name"
	s.agents.Answer.Reply = replyBox{Open: true, Project: "p", Limit: 100, Who: answerTarget{Program: tmuxdesk.ProgramClaude}}
	lines := s.ProjectReplyLines(44)
	for _, l := range lines[:3] {
		if ansi.StringWidth(l) > 44 {
			t.Errorf("%q is wider than the list", l)
		}
	}
	if !strings.Contains(strings.Join(lines, "\n"), "Enter asks first, Esc cancels") {
		t.Errorf("the keys are gone: %q", lines)
	}
}
