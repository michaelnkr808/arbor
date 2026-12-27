package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestARemoteQuestionOfEveryProgramIsWholeOrTakesNoDigit(t *testing.T) {
	long := "make build && " + strings.Repeat("echo step && ", 20) + "rm -rf last-word"
	codexBlock := "Would you like to run the following command?\n$ x\n1. Yes\n2. No\nPress enter to confirm or esc to cancel"
	many := slices.Repeat([]string{"echo step"}, machines.MaxActAbove)
	for _, c := range []struct {
		name          string
		width, height int
		above         []string
		subject       int
		block         string
		why           string
	}{
		{"wrapped", 100, 40, []string{"Run command", long}, 2, "b", ""},
		{"wrapped, from an older Arbor", 100, 40, []string{"Run command", long}, 0, "b", ""},
		{"no room", 100, 10, []string{"Run command", long}, 2, "b", remoteTooShort},
		{"no room, from an older Arbor", 100, 10, []string{"Run command", long}, 0, "b", remoteTooShort},
		{"no room for an option", 100, 8, nil, 0, "b", remoteTooShort},
		{"a line an older Arbor cut", 200, 60, []string{"Run command", strings.Repeat("x", machines.MaxString)}, 0, "b", remoteCut},
		{"lines an older Arbor cut", 200, 80, many, 0, "b", remoteCut},
		{"as many lines, whole", 200, 80, many, len(many), "b", ""},
		{"an older Arbor's text without the command", 200, 60, []string{"a plan"}, 0, codexBlock, remoteCut},
	} {
		for _, k := range programs.All() {
			if !k.Has(programs.NumberedAnswers) {
				continue
			}
			t.Run(k.Name+", "+c.name, func(t *testing.T) {
				g, stub := farScene(t, k, "%412", func(req machines.ActRequest) (machines.ActResult, error) {
					if req.Act != machines.ActPrompt {
						return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "answered ag: Yes"}, nil
					}
					return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "ag asks", Block: c.block, Above: c.above, Subject: c.subject,
						Options: []machines.ActOption{{Number: 1, Label: "Yes, proceed"}, {Number: 2, Label: strings.Repeat("and always allow this ", 14)}}}, nil
				})
				g.m.Update(windowSize(c.width, c.height))
				g.pressOn(t, farKey(k), "A")
				if g.m.remote.mode != remoteAnswer {
					t.Fatalf("A: notice %q", g.m.notice)
				}
				shown := c.why == ""
				screen := ansi.Strip(g.m.View())
				if len(c.above) == 2 && c.above[1] == long && strings.Contains(screen, "last-word") != shown || strings.Contains(screen, "a digit answers") != shown {
					t.Errorf("the panel:\n%s", screen)
				}
				g.pressOn(t, farKey(k), "1")
				if sent := len(stub.sent()); (sent == 2) != shown {
					t.Errorf("%d requests, notice %q", sent, g.m.notice)
				}
				if !shown && g.m.notice != c.why {
					t.Errorf("notice %q", g.m.notice)
				}
			})
		}
	}
}
