package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

func TestEveryTabFitsAt80x24WithoutScrolling(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	e := settingsEnv(t)
	if _, err := e.ws.SetMuted("someone", true); err != nil {
		t.Fatal(err)
	}
	press(e.m, "esc")
	openSettings(e.m)
	send(e.m, tea.WindowSizeMsg{Width: 80, Height: 24})
	for tab := settingsview.TabAgents; tab < settingsview.TabCount; tab++ {
		goTab(t, e.m, tab)
		rows := e.m.keys.RowCount()
		if rows == 0 {
			continue
		}
		first := ansi.Strip(e.m.keys.RowLabel(0))
		first = string([]rune(first)[:min(8, len([]rune(first)))])
		*e.m.keys.Cursor() = rows - 1
		view := ansi.Strip(e.m.View())
		assertFits(t, view, 80, 24)
		if !strings.Contains(view, first) {
			t.Errorf("tab %d scrolls at 80x24: with the cursor on its last row its first row %q is gone:\n%s", tab, first, view)
		}
	}
}

func TestBracesMoveBetweenSettingsSectionsWithVimOnAndOff(t *testing.T) {
	for _, vim := range []bool{true, false} {
		e := settingsEnv(t)
		if !vim {
			e = newHomeEnv(t, true, vimOffSettings())
			send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
			goView(e.m, common.ViewAgents)
			openSettings(e.m)
		}
		if e.m.Vim() != vim {
			t.Fatalf("vim %v, want %v", e.m.Vim(), vim)
		}
		press(e.m, "}")
		if got := *e.m.keys.Cursor(); got != 3 {
			t.Errorf("vim %v: } went to row %d, want 3", vim, got)
		}
		press(e.m, "}")
		press(e.m, "{")
		if got := *e.m.keys.Cursor(); got != 3 {
			t.Errorf("vim %v: } { went to row %d, want 3", vim, got)
		}
		if bar := barOf(e.m); !strings.Contains(bar, "{ } sections") || !strings.Contains(bar, "/ search") {
			t.Errorf("vim %v: the bottom line %q", vim, bar)
		}
	}
}

func settingsAt(t *testing.T, width, height int) *homeEnv {
	t.Helper()
	e := settingsEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: width, Height: height})
	return e
}

func TestAt80ColumnsRowsAreNotMovedInAndKeepTheirValues(t *testing.T) {
	e := settingsAt(t, 80, 24)
	whole := map[settingsview.Tab][]string{
		settingsview.TabAgents:    {"Claude model: sonnet", "Nudge stale brief: 2 days", "Retire idle after: 3 days"},
		settingsview.TabTheme:     {"Program marks: symbols", "Context: wrap up: 150k", "Next after answer: off"},
		settingsview.TabAutopilot: {"Review autopilot PRs: off", "Read decisions logs: on"},
		settingsview.TabAdvanced:  {"Notes run on: Claude Code"},
	}
	for tab, rows := range whole {
		goTab(t, e.m, tab)
		view := ansi.Strip(e.m.View())
		assertFits(t, view, 80, 24)
		for _, row := range rows {
			if !strings.Contains(view, row+" ") {
				t.Errorf("tab %d at 80 columns cuts %q:\n%s", tab, row, view)
			}
			if strings.Contains(view, "   "+row) && !strings.Contains(view, "▎"+row) {
				t.Errorf("tab %d at 80 columns moves %q in:\n%s", tab, row, view)
			}
		}
	}
	e = settingsAt(t, 120, 40)
	goTab(t, e.m, settingsview.TabTheme)
	if view := ansi.Strip(e.m.View()); !strings.Contains(view, "    Next after answer: off") {
		t.Errorf("at 120 columns the rows are not moved in under their heading:\n%s", view)
	}
}

func TestAt80ColumnsTheBottomLineNamesTheSectionKeys(t *testing.T) {
	e := settingsAt(t, 80, 24)
	bar := barOf(e.m)
	for _, want := range []string{"{ } sections", "/ search", "[ ] tabs", "Esc closes"} {
		if !strings.Contains(bar, want) {
			t.Errorf("the 80-column bottom line lacks %q: %q", want, bar)
		}
	}
	if strings.Contains(bar, ": more") {
		t.Errorf("the bottom line keeps : more over a key: %q", bar)
	}
	e = settingsAt(t, 160, 40)
	if bar := barOf(e.m); !strings.Contains(bar, "{ } sections") || !strings.Contains(bar, ": more") || !strings.Contains(bar, "none need you") {
		t.Errorf("the wide bottom line %q", bar)
	}
}

func TestSearchHitsNameTheSectionWhenTheyFit(t *testing.T) {
	e := settingsAt(t, 120, 40)
	press(e.m, "/")
	view := ansi.Strip(e.m.View())
	for _, want := range []string{"Agents › New agents › Claude model", "Theme › Keys › Next after answer", "Autopilot › Limits › Weekly usage cap"} {
		if !strings.Contains(view, want) {
			t.Errorf("the search list lacks %q:\n%s", want, view)
		}
	}
}
