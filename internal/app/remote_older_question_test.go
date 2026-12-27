package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestWhatAnOlderArborSentIsReadFromItsBlock(t *testing.T) {
	rule := strings.Repeat("─", 60)
	list := rule + "\n☐ Plan\nShall I do these?\n1. delete the folder\n2. push\n1. Yes\n2. No\nEnter to select · ↑/↓ to navigate · Esc to cancel"
	command := "Would you like to run the following command?\n$ ls\n1. Yes\n2. No\nPress enter to confirm or esc to cancel"
	edit := "Would you like to make the following edits?\nDescription: x\n1. Yes\n2. No\nPress enter to confirm or esc to cancel"
	permission := rule + "\nBash command\necho a" + string(rune(0x202e)) + "b\nDo you want to proceed?\n1. Yes\n2. No\nEsc to cancel · Tab to amend"
	for name, c := range map[string]struct {
		program, block, above, shows string
	}{
		"a list in the question":         {programs.IDClaudeCode, list, "☐ Plan\nShall I do these?", "1. delete the folder"},
		"a character that hides":         {programs.IDClaudeCode, permission, "Bash command\necho a b\nDo you want to proceed?", ""},
		"a command":                      {programs.IDCodex, command, "Would you like to run the following command?\n$ ls", "$ ls"},
		"a command that may start above": {programs.IDCodex, strings.Repeat("echo step\n", 24) + command, "Would you like to run the following command?\n$ ls", ""},
		"a file edit":                    {programs.IDCodex, edit, "Would you like to make the following edits?\nDescription: x", ""},
	} {
		t.Run(name, func(t *testing.T) {
			k := programs.ByID(c.program)
			g, stub := farScene(t, k, "%412", func(req machines.ActRequest) (machines.ActResult, error) {
				if req.Act != machines.ActPrompt {
					return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "answered ag: Yes"}, nil
				}
				return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "ag asks", Block: c.block, Above: strings.Split(c.above, "\n"),
					Options: []machines.ActOption{{Number: 1, Label: "Yes"}, {Number: 2, Label: "No"}}}, nil
			})
			g.m.Update(windowSize(120, 50))
			g.pressOn(t, farKey(k), "A")
			if screen := ansi.Strip(g.m.View()); c.shows != "" && !strings.Contains(screen, c.shows) {
				t.Errorf("the panel lacks %q:\n%s", c.shows, screen)
			}
			g.pressOn(t, farKey(k), "1")
			calls := stub.sent()
			if c.shows == "" && (len(calls) != 1 || g.m.notice != remoteCut) || c.shows != "" && (len(calls) != 2 || calls[1].req.Block != c.block) {
				t.Errorf("%d requests, notice %q", len(calls), g.m.notice)
			}
		})
	}
}

func TestAGrokCardWithAHiddenLineTakesNoDigitHere(t *testing.T) {
	k := programs.ByID(programs.IDGrok)
	g, stub := farScene(t, k, "%412", func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "ag asks", Block: "b", Above: append(strings.Split(strings.Repeat("opening\n", 30), "\n"), "rm -rf x"), Subject: 1,
			Options: []machines.ActOption{{Number: 1, Label: "Yes, proceed"}, {Number: 2, Label: "No, reject"}}}, nil
	})
	g.m.Update(windowSize(100, 30))
	g.pressOn(t, farKey(k), "A")
	if screen := ansi.Strip(g.m.View()); strings.Contains(screen, "Enter shows the whole prompt") {
		t.Errorf("Enter does not do that here:\n%s", screen)
	}
	g.pressOn(t, farKey(k), "1")
	if len(stub.sent()) != 1 || g.m.notice != remoteTooShort {
		t.Errorf("%d requests, notice %q", len(stub.sent()), g.m.notice)
	}
}
