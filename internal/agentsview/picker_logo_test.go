package agentsview

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestThePickersProgramLineCarriesTheLogoOnlyWhenLogosAreOn(t *testing.T) {
	if !ui.HasProgramLogos() {
		for _, k := range programs.All() {
			ui.AddProgramLogo(k.ID, []byte(k.ID+" picture"))
		}
	}
	t.Cleanup(func() { ui.SetProgramLogos(false) })
	c := AgentChoice{Kind: choiceProgram, startProgram: tmuxdesk.ProgramCodex}
	ui.SetProgramLogos(false)
	if got := c.Label(); got != "Program: Codex" {
		t.Errorf("logos off: %q", got)
	}
	ui.SetProgramLogos(true)
	got := c.Label()
	if !strings.HasPrefix(got, "Program: ") || !strings.HasSuffix(got, " Codex") || ansi.StringWidth(got) != len("Program: xx Codex") {
		t.Errorf("logos on: %q", got)
	}
	if drawn := ui.DrawLogos(got); strings.Count(drawn, string(rune(0x10EEEE))) != 2 {
		t.Errorf("drawn %q", drawn)
	}
}
