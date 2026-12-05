package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestSettingsListMarksBadRowsAndKeepsTheMarkWhenCut(t *testing.T) {
	out := ansi.Strip(RenderSettingsList(SettingsList{
		Heading: "‹ Roles ›",
		Rows: []SettingsRow{
			{Text: "Fine"},
			{Text: "A very long role name that does not fit", Bad: true},
		},
		Cursor: 0, Width: 20, Height: 5,
	}))
	lines := strings.Split(out, "\n")
	if len(lines) != 3 || strings.TrimSpace(lines[0]) != "‹ Roles ›" || lines[1] != "▎Fine               " {
		t.Fatalf("list = %q", lines)
	}
	if !strings.HasPrefix(lines[2], " ✗ A very long") || ansi.StringWidth(lines[2]) > 20 {
		t.Errorf("bad row = %q", lines[2])
	}
}

func TestSettingsListPutsABlankLineBeforeEachHeadingAfterTheFirst(t *testing.T) {
	out := ansi.Strip(RenderSettingsList(SettingsList{Rows: []SettingsRow{{Text: "a", Head: "One"}, {Text: "b"}, {Text: "c", Head: "Two"}}, Cursor: 0, Width: 10, Height: 8}))
	lines := strings.Split(out, "\n")
	if len(lines) < 5 || !strings.Contains(lines[0], "One") || strings.TrimSpace(lines[3]) != "" || !strings.Contains(lines[4], "Two") {
		t.Errorf("lines = %q", lines)
	}
}

func TestSettingsListScrollsToTheCursorBelowTheHeading(t *testing.T) {
	var rows []SettingsRow
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		rows = append(rows, SettingsRow{Text: name})
	}
	out := ansi.Strip(RenderSettingsList(SettingsList{Heading: "H", Rows: rows, Cursor: 4, Width: 10, Height: 3}))
	if out != " H\n d        \n▎e        " {
		t.Errorf("scrolled list = %q", out)
	}
}

func TestSettingsTabStripHighlightsOneTabAndFits(t *testing.T) {
	names := []string{"General", "Backends", "Roles", "Notifications"}
	out := ansi.Strip(RenderSettingsTabStrip(names, 2, 54))
	if !strings.Contains(out, "General") || !strings.Contains(out, "Notifications") {
		t.Errorf("strip = %q", out)
	}
	for width := 1; width <= 60; width++ {
		if got := ansi.StringWidth(RenderSettingsTabStrip(names, 0, width)); got > width {
			t.Errorf("width %d: strip is %d wide", width, got)
		}
	}
}

func TestSettingsDetailShowsProblemQuestionAndKeys(t *testing.T) {
	d := SettingsDetail{Tabs: []string{"A", "B"}, Current: 1, Title: "Worker", Problem: "backend can't do this", Keys: "n new", Extra: []string{"kind: agent"}}
	out := ansi.Strip(RenderSettingsDetail(d, 50, 20))
	for _, want := range []string{"A  B", "Worker", "backend can't do this", "kind: agent", "n new"} {
		if !strings.Contains(out, want) {
			t.Errorf("detail lacks %q:\n%s", want, out)
		}
	}
	d.Question = "Delete x.md? y/n"
	out = ansi.Strip(RenderSettingsDetail(d, 50, 20))
	if !strings.Contains(out, "Delete x.md? y/n") || strings.Contains(out, "n new") {
		t.Errorf("question should replace the keys:\n%s", out)
	}
}
