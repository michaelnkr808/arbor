package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheRemoteStartRowSaysSkipOnlyForAProgramWithASkipFlag(t *testing.T) {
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
				if got, want := strings.Contains(screen, "skip perms"), k.Launch().SkipFlag != ""; got != want {
					t.Errorf("says skip perms: %v, has a skip flag: %v\n%s", got, want, screen)
				}
			})
		}
	}
}
