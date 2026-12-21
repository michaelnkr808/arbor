package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The held-message mark: a pencil after the name in the accent, dim for a
// message that waits for r, Enter, beside the lead's mark, and the row keeps
// its width.
func TestHeldMarkAfterTheName(t *testing.T) {
	withTrueColor(t)
	row := renderOneRow(OneRow{Kind: OneAgent, Letter: "F", Name: "busy", State: "work", Class: OneWorking, Held: true}, 40)
	if got := ansi.Strip(row); !strings.Contains(got, "busy "+HeldMark) || ansi.StringWidth(got) != 40 {
		t.Errorf("row %q", got)
	}
	if want := sgrOpen(ThemeOn(ThemeAccent)); !strings.Contains(row, want+HeldMark) {
		t.Errorf("the mark is not in the accent in %q", row)
	}
	draft := renderOneRow(OneRow{Kind: OneAgent, Letter: "F", Name: "busy", State: "idle", Class: OneIdle, Held: true, HeldDraft: true}, 40)
	if want := sgrOpen(ThemeOn(ThemeDim)); !strings.Contains(draft, want+HeldMark) {
		t.Errorf("a draft's mark is not dim in %q", draft)
	}
	both := ansi.Strip(renderOneRow(OneRow{Kind: OneAgent, Letter: "F", Name: "lead", State: "work", Class: OneWorking, Lead: true, Held: true}, 40))
	if !strings.Contains(both, "lead "+LeadMark+" "+HeldMark) {
		t.Errorf("row %q", both)
	}
	if tiny := ansi.Strip(renderOneRow(OneRow{Kind: OneAgent, Letter: "F", Name: "busy", Held: true}, 12)); ansi.StringWidth(tiny) != 12 {
		t.Errorf("tiny row %q", tiny)
	}
}
