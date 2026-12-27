package main

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func questionOf(t *testing.T, k programs.Kind, command string) string {
	t.Helper()
	switch k.ID {
	case programs.IDClaudeCode:
		rule := strings.Repeat("─", 60)
		return rule + "\n Bash command\n Do the thing\n" + strings.Repeat("╌", 60) + "\n │ " + strings.ReplaceAll(command, "\n", "\n │ ") + "\n" + strings.Repeat("╌", 60) +
			"\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel · Tab to amend\n"
	case programs.IDCodex:
		return "• chatter\n  1. more chatter\n\n  Would you like to run the following command?\n  Environment: local\n  $ " + strings.ReplaceAll(command, "\n", "\n    ") +
			"\n\n› 1. Yes, proceed (y)\n  2. No (esc)\n\n  Press enter to confirm or esc to cancel\n"
	case programs.IDGrok:
		return strings.Replace(cardScreen(t, "approval-command-captured-130x42"), "│ touch approval-test.txt", "│ "+command, 1)
	}
	t.Fatalf("%s takes A now and has no question here", k.Name)
	return ""
}

func TestAWholeCommandReachesTheOtherComputerOrNoDigitIsTaken(t *testing.T) {
	for _, k := range programs.All() {
		if !k.Has(programs.NumberedAnswers) {
			continue
		}
		t.Run(k.Name, func(t *testing.T) {
			ops := opsOf(t, k)
			ops.screen = questionOf(t, k, "touch a-file")
			look := runActLine(t, ops, askWhole(k, machines.ActPrompt))
			if !look.Done || look.Subject == 0 || !strings.Contains(strings.Join(look.Above[len(look.Above)-look.Subject:], "\n"), "touch a-file") {
				t.Fatalf("the look: %+v", look)
			}
			if strings.Contains(strings.Join(look.Above, "\n"), "chatter") {
				t.Errorf("more than the question: %q", look.Above)
			}
			if k.AnswersCardOnly() {
				return
			}
			for name, command := range map[string]string{
				"too long a line":    "echo " + strings.Repeat("x", machines.MaxString),
				"a hidden character": "echo a" + string(rune(0x202e)) + "b",
			} {
				ops.screen = questionOf(t, k, command)
				p := tmuxdesk.ParsePromptFor(k.Program, ops.screen)
				if !p.Answerable() {
					t.Fatalf("%s: no question", name)
				}
				answer := askWhole(k, machines.ActAnswer)
				answer.Choice, answer.Block = 1, p.Block
				for _, req := range []machines.ActRequest{askWhole(k, machines.ActPrompt), answer} {
					if r := runActLine(t, ops, req); r.Done || !strings.Contains(r.Said, "can't be shown whole on another computer; press Enter") || len(ops.answers) != 0 {
						t.Errorf("%s, %s: %+v, pressed %v", name, req.Act, r, ops.answers)
					}
				}
			}
		})
	}
}

func TestACommandOfTooManyLinesIsNotCutForTheOtherComputer(t *testing.T) {
	k := programs.ByID(programs.IDClaudeCode)
	ops := opsOf(t, k)
	ops.screen = questionOf(t, k, "echo start"+strings.Repeat("\necho step", machines.MaxActAbove))
	if r := runActLine(t, ops, askWhole(k, machines.ActPrompt)); r.Done || !strings.Contains(r.Said, "can't be shown whole") {
		t.Errorf("%+v", r)
	}
}
