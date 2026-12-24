package mcpview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheMCPTabNamesProgramsAsTheRestOfArborDoes(t *testing.T) {
	for id, name := range map[string]string{
		programs.IDCodex: ProgramCodex, programs.IDOpenCode: ProgramOpenCode, programs.IDMuse: ProgramMuse,
		programs.IDGrok: ProgramGrok, programs.IDAntigravity: ProgramAntigravity,
	} {
		if want := programs.ByID(id).Name; name != want {
			t.Errorf("%q, want %q", name, want)
		}
	}
}
