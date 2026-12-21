package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// An agent that keeps an old list of MCP servers: a dim mark after its name,
// after the lead's and the held marks, and the row keeps its width; no room,
// no mark.
func TestOldMCPMarkIsDimAfterTheName(t *testing.T) {
	withTrueColor(t)
	row := renderOneRow(OneRow{Kind: OneAgent, Letter: "F", Name: "fixer", State: "idle", Class: OneIdle, OldMCP: true}, 40)
	if got := ansi.Strip(row); !strings.Contains(got, "fixer "+OldMCPMark) || ansi.StringWidth(got) != 40 {
		t.Errorf("row %q", got)
	}
	if want := sgrOpen(ThemeOn(ThemeDim)); !strings.Contains(row, want+OldMCPMark) {
		t.Errorf("the mark is not dim in %q", row)
	}
	all := ansi.Strip(renderOneRow(OneRow{Kind: OneAgent, Letter: "F", Name: "lead", State: "work", Class: OneWorking, Lead: true, Held: true, OldMCP: true}, 40))
	if !strings.Contains(all, "lead "+LeadMark+" "+HeldMark+" "+OldMCPMark) {
		t.Errorf("row %q", all)
	}
	if plain := ansi.Strip(renderOneRow(OneRow{Kind: OneAgent, Letter: "F", Name: "fixer", State: "idle", Class: OneIdle}, 40)); strings.Contains(plain, OldMCPMark) {
		t.Errorf("a row without the flag has the mark: %q", plain)
	}
	if tiny := ansi.Strip(renderOneRow(OneRow{Kind: OneAgent, Letter: "F", Name: "fixer", OldMCP: true}, 12)); ansi.StringWidth(tiny) != 12 {
		t.Errorf("tiny row %q", tiny)
	}
}
