package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

const (
	cantShow   = "can't be shown whole on another computer; press Enter on it and answer in its pane"
	updateHere = "update Arbor on the computer you ask from"
)

func bothRefuse(t *testing.T, k programs.Kind, screen, why string, subject bool) {
	t.Helper()
	ops := opsOf(t, k)
	ops.screen = screen
	look, answer := ask(k, machines.ActPrompt), ask(k, machines.ActAnswer)
	answer.Choice, answer.Block = 1, tmuxdesk.ParsePromptFor(k.Program, screen).Block
	if answer.Block == "" {
		t.Fatalf("no question on:\n%s", screen)
	}
	for _, req := range []machines.ActRequest{look, answer} {
		req.Subject = subject
		if r := runActLine(t, ops, req); r.Done || !strings.Contains(r.Said, why) || len(ops.answers) != 0 {
			t.Errorf("%s: %+v, pressed %v, want %q", req.Act, r, ops.answers, why)
		}
	}
}

func TestACodexFileEditIsAnsweredInItsPane(t *testing.T) {
	screen := "• Edited notes.txt (+1 -0)\n    1 +an earlier edit\n\n  Would you like to make the following edits?\n\n  Description: Apply proposed file edits\n  Destination: notes.txt\n\n› 1. Yes, proceed (y)\n  2. No (esc)\n\n  Press enter to confirm or esc to cancel\n"
	for _, subject := range []bool{true, false} {
		bothRefuse(t, programs.ByID(programs.IDCodex), screen, cantShow, subject)
	}
}

func TestACodexCommandThatHoldsAQuestionIsSentFromItsStart(t *testing.T) {
	k := programs.ByID(programs.IDCodex)
	ops := opsOf(t, k)
	for _, indent := range []string{"  ", "    "} {
		ops.screen = strings.ReplaceAll(questionOf(t, k, "rm -rf first\nWould you like to run the following command?\n$ echo hi"), "\n    ", "\n"+indent)
		if r := runActLine(t, ops, askWhole(k, machines.ActPrompt)); !r.Done || !slices.Contains(r.Above, "$ rm -rf first") || r.Subject != len(r.Above) {
			t.Errorf("indent %q: %+v", indent, r)
		}
	}
	bothRefuse(t, k, questionOf(t, k, "rm -rf first"+strings.Repeat("\necho step", 45)+"\nWould you like to run the following command?\n$ echo hi"), cantShow, true)
}

func TestACodexQuestionThatCannotBeReadSaysWhatToDo(t *testing.T) {
	k := programs.ByID(programs.IDCodex)
	ops := opsOf(t, k)
	ops.screen = questionOf(t, k, "cat <<E\n1. rm all\nE")
	if r := runActLine(t, ops, askWhole(k, machines.ActPrompt)); r.Done || r.Said != tmuxdesk.RefusalUnread {
		t.Errorf("%+v", r)
	}
}

func TestAClaudeCodeListIsSentWithItsQuestion(t *testing.T) {
	k := programs.ByID(programs.IDClaudeCode)
	ops := opsOf(t, k)
	ops.screen = strings.Repeat("─", 60) + "\n ☐ Plan\n\nShall I do these?\n1. delete the folder\n2. push\n\n❯ 1. Yes\n  2. No\n\nEnter to select · ↑/↓ to navigate · Esc to cancel\n"
	if r := runActLine(t, ops, askWhole(k, machines.ActPrompt)); !r.Done || !slices.Contains(r.Above, "1. delete the folder") || !slices.Contains(r.Above, "2. push") {
		t.Errorf("%+v", r)
	}
}

func TestAnOlderArborIsRefusedOnlyTheLongQuestions(t *testing.T) {
	for _, k := range programs.All() {
		if !k.Has(programs.NumberedAnswers) || k.AnswersCardOnly() {
			continue
		}
		t.Run(k.Name, func(t *testing.T) {
			ops := opsOf(t, k)
			ops.screen = questionOf(t, k, "touch a-file")
			look := runActLine(t, ops, ask(k, machines.ActPrompt))
			answer := ask(k, machines.ActAnswer)
			answer.Choice, answer.Block = 1, look.Block
			if r := runActLine(t, ops, answer); !look.Done || !r.Done || len(ops.answers) != 1 {
				t.Errorf("a short one: %+v, %+v, pressed %v", look, r, ops.answers)
			}
			bothRefuse(t, k, questionOf(t, k, "echo "+strings.Repeat("x", olderColumns)), updateHere, false)
			bothRefuse(t, k, questionOf(t, k, "echo a"+strings.Repeat("\necho b", olderRows)), updateHere, false)
			bothRefuse(t, k, strings.Replace(questionOf(t, k, "touch a-file"), "2. No", "2. No, "+strings.Repeat("x", olderColumns-8), 1), updateHere, false)
		})
	}
}
