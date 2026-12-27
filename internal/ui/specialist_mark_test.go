package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestASpecialistHasAHollowDiamondWhereTheLeadHasAFullOne(t *testing.T) {
	withTrueColor(t)
	row := OneRow{Kind: OneAgent, Letter: "F", Name: "tester", State: "idle", Class: OneIdle, Held: true}
	lead, spec := row, row
	lead.Lead, spec.Specialist = true, true
	for width := 14; width <= 60; width++ {
		l, s := ansi.Strip(renderOneRow(lead, width)), ansi.Strip(renderOneRow(spec, width))
		if strings.ReplaceAll(l, LeadMark, "◇") != s {
			t.Errorf("width %d:\n%q\n%q", width, l, s)
		}
	}
	if s := ansi.Strip(renderOneRow(spec, 40)); !strings.Contains(s, "tester ◇ "+HeldMark) {
		t.Errorf("wide: %q", s)
	}
	drawn := renderOneRow(spec, 40)
	if strings.Contains(drawn, sgrOpen(ThemeOn(ThemeAccent))+"◇") {
		t.Errorf("as bright as the lead's: %q", drawn)
	}
}

func TestTheHelpPageShowsEveryLineOfTheLegend(t *testing.T) {
	v := HelpView{Title: "the one screen", Keys: []HelpKey{{Keys: "c", Does: "start"}}, Legend: "programs\n" + PositionLegend()}
	got := ansi.Strip(RenderHelp(v, 100, 30))
	for _, want := range []string{"programs", "◆ lead  ◇ specialist"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	for i := 0; i < 60; i++ {
		v.Keys = append(v.Keys, HelpKey{Keys: "x", Does: "more"})
	}
	if lines := strings.Split(RenderHelp(v, 100, 20), "\n"); len(lines) != 20 {
		t.Errorf("%d lines in a window of 20", len(lines))
	}
}
