package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func askWhole(k programs.Kind, act string) machines.ActRequest {
	r := ask(k, act)
	r.Subject = true
	return r
}

func TestAGrokCardIsShownWholeAndAnsweredFromAnotherComputer(t *testing.T) {
	k := programs.ByID(programs.IDGrok)
	ops := opsOf(t, k)
	ops.screen = cardScreen(t, "approval-command-captured-130x42")
	look := runActLine(t, ops, askWhole(k, machines.ActPrompt))
	if !look.Done || look.Subject == 0 || !slices.Contains(look.Above[len(look.Above)-look.Subject:], "touch approval-test.txt") {
		t.Fatalf("the look: %+v", look)
	}
	answer := askWhole(k, machines.ActAnswer)
	answer.Choice, answer.Block = 3, look.Block
	if r := runActLine(t, ops, answer); !r.Done || len(ops.answers) != 1 || ops.answers[0] != 3 {
		t.Errorf("the answer: %+v, pressed %v", r, ops.answers)
	}
	ops.screen = strings.Replace(ops.screen, "│ touch approval-test.txt", "│ touch approval-test.txt && rm -r proj", 1)
	if r := runActLine(t, ops, answer); r.Done || !strings.Contains(r.Said, "changed; look again") || len(ops.answers) != 1 {
		t.Errorf("a changed card: %+v, pressed %v", r, ops.answers)
	}
}

func TestAGrokCardArborCannotAnswerSaysWhyToAnotherComputer(t *testing.T) {
	k := programs.ByID(programs.IDGrok)
	for name, why := range map[string]string{
		"approval-command-captured-45x24":           tmuxdesk.RefusalGrokCut,
		"approval-focus-scrollback-captured-130x42": tmuxdesk.RefusalGrokKeys,
		"trust-question":                            k.Lacks(programs.TrustQuestion),
		"idle-empty":                                "ag is not asking a numbered question",
	} {
		ops := opsOf(t, k)
		ops.screen = cardScreen(t, name)
		if r := runActLine(t, ops, askWhole(k, machines.ActPrompt)); r.Done || r.Said != why {
			t.Errorf("%s: %+v, want %q", name, r, why)
		}
	}
}

func TestAnOlderArborIsNotShownAGrokCardItWouldCut(t *testing.T) {
	k := programs.ByID(programs.IDGrok)
	ops := opsOf(t, k)
	ops.screen = cardScreen(t, "approval-command-captured-130x42")
	answer := ask(k, machines.ActAnswer)
	answer.Choice, answer.Block = 3, tmuxdesk.ParsePromptFor(k.Program, ops.screen).Block
	for _, req := range []machines.ActRequest{ask(k, machines.ActPrompt), answer} {
		if r := runActLine(t, ops, req); r.Done || !strings.HasPrefix(r.Said, "update Arbor on the computer you ask from") || len(ops.answers) != 0 {
			t.Errorf("%s: %+v, pressed %v", req.Act, r, ops.answers)
		}
	}
}

func TestAReportSaysItSendsEveryProgramsPane(t *testing.T) {
	if !snapshot("h", nil).AllPanes {
		t.Error("the report does not say so")
	}
}
