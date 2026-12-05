package ui

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// The panels opened from ":" look like the one screen: every character sits on
// the theme background (no gap where the terminal's own colour would show), no
// reverse video anywhere, and the selected row has the amber bar.

var sgrRe = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// themeProblems walks styled text and reports reverse video and characters drawn
// with no background colour.
func themeProblems(s string) (reverse bool, bare string) {
	bg := false
	pos := 0
	for _, loc := range sgrRe.FindAllStringSubmatchIndex(s, -1) {
		for _, r := range s[pos:loc[0]] {
			if !bg && r != '\n' && bare == "" {
				bare = string(r)
			}
		}
		pos = loc[1]
		params := strings.Split(s[loc[2]:loc[3]], ";")
		if s[loc[2]:loc[3]] == "" {
			bg = false
			continue
		}
		for i := 0; i < len(params); i++ {
			n, _ := strconv.Atoi(params[i])
			switch {
			case n == 0:
				bg = false
			case n == 7:
				reverse = true
			case n == 48:
				bg = true
				if i+1 < len(params) && params[i+1] == "2" {
					i += 4
				} else {
					i += 2
				}
			case n == 38:
				if i+1 < len(params) && params[i+1] == "2" {
					i += 4
				} else {
					i += 2
				}
			case n == 49:
				bg = false
			case n >= 40 && n <= 47, n >= 100 && n <= 107:
				bg = true
			}
		}
	}
	for _, r := range s[pos:] {
		if !bg && r != '\n' && bare == "" {
			bare = string(r)
		}
	}
	return reverse, bare
}

func TestPanelsAreOnTheThemeBackground(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })

	// Not focused: a focused cursor is deliberately reversed amber (see
	// TestNewInputCursorIsAStillAmberBlockAfterFocus); the rest must not be.
	in := NewInput()
	in.Prompt = "> "
	in.SetValue("sonnet")
	in.SetCursor(2)

	parts := map[string]string{
		"settings list": RenderSettingsList(SettingsList{Heading: "‹ General ›", Cursor: 1, Width: 30, Height: 8,
			Rows: []SettingsRow{{Text: "Vim: on"}, {Text: "Editor: none", Bad: true}, {Text: "a note", Dim: true, Head: "Heading"}}}),
		"settings detail": RenderSettingsDetail(SettingsDetail{Tabs: []string{"General", "Backends"}, Current: 1, Title: "Vim mode", Value: "on",
			Problem: "it does not work", Explain: "A paragraph of plain words that has to wrap across lines.", Extra: []string{"extra"},
			Keys: "↵ changes it", Input: in.View()}, 30, 20),
		"settings question": RenderSettingsDetail(SettingsDetail{Title: "Role", Question: "Delete it? y/n"}, 30, 10),
		"empty detail":      RenderEmptyDetail("Select a row to see it here.", 20, 4),
	}
	for name, text := range parts {
		reverse, bare := themeProblems(text)
		if reverse {
			t.Errorf("%s: reverse video:\n%q", name, text)
		}
		if bare != "" {
			t.Errorf("%s: %q is drawn with no background colour:\n%q", name, bare, text)
		}
	}
}

func TestPanelSelectedRowHasTheBar(t *testing.T) {
	set := ansi.Strip(RenderSettingsList(SettingsList{Heading: "H", Cursor: 0, Width: 20, Height: 4, Rows: []SettingsRow{{Text: "x", Bad: true}, {Text: "y"}}}))
	if sl := strings.Split(set, "\n"); !strings.HasPrefix(sl[1], "▎✗ x") {
		t.Errorf("a selected row with a problem keeps its mark after the bar:\n%s", set)
	}
}

func TestPanelTabStripShowsTheCurrentTabInAccent(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
	strip := RenderSettingsTabStrip([]string{"General", "Backends"}, 1, 40)
	if got := ansi.Strip(strip); !strings.Contains(got, "General") || !strings.Contains(got, "Backends") {
		t.Errorf("the strip lost a tab: %q", got)
	}
	if !strings.Contains(strip, "200;150;102") { // the accent #c89666
		t.Errorf("the current tab is not accent coloured: %q", strip)
	}
	if reverse, _ := themeProblems(strip); reverse {
		t.Errorf("the tab strip uses reverse video: %q", strip)
	}
}
