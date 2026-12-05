package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func withTrueColor(t *testing.T) {
	t.Helper()
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
}

// The lead's mark is drawn in the theme's accent in Arbor's own dark look, in a
// light kitty theme and in a dark one, always on the theme background and
// never as reverse video.
func TestLeadMarkFollowsTheTheme(t *testing.T) {
	withTrueColor(t)
	was := CurrentPalette()
	t.Cleanup(func() { ApplyTheme(was) })
	palettes := map[string]Palette{"arbor": ArborPalette}
	for _, conf := range []string{"kitty-ayu.conf", "kitty-gruvbox-light.conf", "kitty-solarized-light.conf", "kitty-black-grey.conf"} {
		p, err := LoadKittyPalette("testdata/" + conf)
		if err != nil {
			t.Fatal(err)
		}
		palettes[conf] = p
	}
	for name, p := range palettes {
		ApplyTheme(p)
		row := renderOneRow(OneRow{Kind: OneAgent, Letter: "F", Name: "needy", State: "asks", Class: OneNeedsYou, Lead: true}, 40)
		if got := ansi.Strip(row); !strings.Contains(got, "needy "+LeadMark) {
			t.Errorf("%s: no mark: %q", name, got)
		}
		if reverse, bare := themeProblems(row); reverse || bare != "" {
			t.Errorf("%s: reverse=%v bare=%q in %q", name, reverse, bare, row)
		}
		// the mark's own colour is the accent of that palette
		want := sgrOpen(ThemeOn(ThemeAccent))
		if !strings.Contains(row, want+LeadMark) {
			t.Errorf("%s: the mark is not in the accent (%q) in %q", name, want, row)
		}
	}
}

func TestLeadMarkGivesWayToATinyRow(t *testing.T) {
	row := ansi.Strip(renderOneRow(OneRow{Kind: OneAgent, Letter: "F", Name: "needy", State: "asks", Class: OneNeedsYou, Lead: true}, 14))
	if ansi.StringWidth(row) != 14 {
		t.Errorf("row is %d wide: %q", ansi.StringWidth(row), row)
	}
}

// RenderOneBrief fills the pane exactly and handles its three states.
func TestRenderOneBriefStates(t *testing.T) {
	cases := map[string]struct {
		b    OneBrief
		want string
	}{
		"no lead": {OneBrief{Project: "p"}, "No lead yet"},
		"empty":   {OneBrief{Project: "p", Lead: "plan", Exists: true}, "plan is the lead but hasn't written the brief yet"},
		"written": {OneBrief{Project: "p", Lead: "plan", Exists: true, Written: true, Text: "# Brief\n\n## Goal\nShip it.\n", Age: "2h"}, "lead · plan · 2h"},
		// a brief with no lead is still shown, and says how to get one
		"no lead, file": {OneBrief{Project: "p", Exists: true, Written: true, Text: "## Goal\nShip it.\n", Age: "5m"}, "no lead · 5m"},
		// the panel: no file, no lead
		"panel no file":    {OneBrief{Project: "p", Panel: true}, "no lead · no file yet"},
		"panel no lead":    {OneBrief{Project: "p", Panel: true}, ":lead on an agent's row sets one"},
		"panel rule":       {OneBrief{Project: "p", Lead: "plan", Panel: true}, "Agents are told to read"},
		"panel lead, file": {OneBrief{Project: "p", Lead: "plan", Exists: true, Written: true, Text: "## Goal\nShip it.\n", Age: "1d", Panel: true}, "Ship it."},
	}
	for name, c := range cases {
		for _, h := range []int{2, 9, 30} {
			out := RenderOneBrief(c.b, 60, h)
			if len(out) != h {
				t.Fatalf("%s h=%d: %d lines", name, h, len(out))
			}
			for _, l := range out {
				if ansi.StringWidth(l) != 60 {
					t.Errorf("%s h=%d: a line is %d wide", name, h, ansi.StringWidth(l))
				}
			}
		}
		if got := ansi.Strip(strings.Join(RenderOneBrief(c.b, 60, 30), "\n")); !strings.Contains(got, c.want) {
			t.Errorf("%s: no %q in\n%s", name, c.want, got)
		}
	}
	if got := OneBriefTitle(OneBrief{Project: "arbor"}); got != "brief · arbor" {
		t.Errorf("title %q", got)
	}
}
