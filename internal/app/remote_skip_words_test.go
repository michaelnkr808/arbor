package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheRemoteStartRowTakesTheOtherComputersWordFirst(t *testing.T) {
	for _, k := range programs.All() {
		for _, perms := range []string{"", "Permissions: skip"} {
			t.Run(k.Name+"/"+perms, func(t *testing.T) {
				g := newGuardScene(t, false)
				c := studioChoices()
				c.Skip, c.Opening = true, k.Program
				c.Programs = []machines.ActProgram{{Word: k.Program, Name: k.Name, Perms: perms,
					Models: []machines.ActLine{{Name: "default"}}, Efforts: map[string][]machines.ActLine{"": {{Name: "default"}}}}}
				stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
					return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "x", Start: c}, nil
				})
				g.pressOn(t, alphaRow, "c")
				screen := ansi.Strip(g.m.View())
				if !strings.Contains(screen, "Start "+k.Name) {
					t.Fatalf("no start row:\n%s", screen)
				}
				want := perms != "" || k.Launch().SkipFlag != ""
				if got := strings.Contains(screen, "skip perms"); got != want {
					t.Errorf("says skip perms: %v, want %v\n%s", got, want, screen)
				}
			})
		}
	}
}

func remoteStartScreen(t *testing.T, program machines.ActProgram, skip bool, width int) string {
	t.Helper()
	g := newGuardScene(t, false)
	c := studioChoices()
	c.Skip, c.Opening = skip, program.Word
	c.Programs = []machines.ActProgram{program}
	stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "x", Start: c}, nil
	})
	g.pressOn(t, alphaRow, "c")
	g.m.Update(windowSize(width, 40))
	screen := ansi.Strip(g.m.View())
	if !strings.Contains(screen, "Start ") {
		t.Fatalf("no start row:\n%s", screen)
	}
	return screen
}

func startRowText(screen string) string {
	for _, row := range strings.Split(screen, "\n") {
		if strings.Contains(row, "▶ Start") {
			return row
		}
	}
	return ""
}

func TestANarrowRemoteStartRowKeepsTheSkipWords(t *testing.T) {
	for _, k := range programs.All() {
		for _, width := range []int{80, 60, 50, 40} {
			t.Run(fmt.Sprintf("%s/%d", k.Name, width), func(t *testing.T) {
				model := "A Rather Long Model Name 5.6"
				perms := "Permissions: skip"
				if k.Launch().SkipFlag == "" {
					perms = "Permissions: " + k.Warning
				}
				row := startRowText(remoteStartScreen(t, machines.ActProgram{Word: k.Program, Name: k.Name, Perms: perms,
					Model: model, Effort: "high", Models: []machines.ActLine{{Name: model, Value: model}},
					Efforts: map[string][]machines.ActLine{model: {{Name: "high", Value: "high"}}}}, true, width))
				if got, want := strings.Contains(row, "skip perms"), k.Launch().SkipFlag != ""; got != want {
					t.Errorf("says skip perms: %v, want %v: %q", got, want, row)
				}
			})
		}
	}
}

func TestAProgramThisBuildDoesNotKnowSaysWhatItsComputerSays(t *testing.T) {
	for perms, want := range map[string]bool{"Permissions: skip": true, "Permissions: ask": false, "": false} {
		row := startRowText(remoteStartScreen(t, machines.ActProgram{Word: "newcli", Name: "New CLI", Perms: perms,
			Models: []machines.ActLine{{Name: "default"}}, Efforts: map[string][]machines.ActLine{"": {{Name: "default"}}}}, true, 120))
		if got := strings.Contains(row, "skip perms"); got != want {
			t.Errorf("%q: says skip perms: %v, want %v: %q", perms, got, want, row)
		}
	}
}
