package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// A refusal that is longer than the bottom line wraps, so its point shows.
func TestNoticeWrapsInsteadOfBeingCut(t *testing.T) {
	sc := oneScene(t, 40, 24)
	m := sc.m
	m.notice = "Couldn't show it beside Arbor: that pane is already shown by another Arbor window"
	screen := oneScreenText(m)
	flat := strings.Join(strings.Fields(screen[strings.LastIndex(screen, "Couldn't"):]), " ")
	if !strings.Contains(flat, "already shown by another Arbor window") || strings.Contains(flat, "…") {
		t.Errorf("the notice was cut:\n%s", screen)
	}
	if lines := strings.Split(screen, "\n"); len(lines) != 24 {
		t.Errorf("the screen is %d lines, want 24", len(lines))
	}
}

// A notice names a worktree by its short form, never the whole temp path.
func TestNoticeNeverPrintsALongPath(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	long := "/private/tmp/claude-501/-Users-someone-Desktop-Arbor/0081ca35/scratchpad/arbor-home/worktrees/proj/wm"
	m.notice = "Merged into arbor/wm in " + long + ", but the summary could not be typed into it"
	screen := oneScreenText(m)
	if strings.Contains(screen, "/private/tmp") || !strings.Contains(screen, "…/proj/wm") || !strings.Contains(screen, "could not be typed into it") {
		t.Errorf("the notice:\n%s", screen)
	}
}

// The inbox's pane does not name c, which does nothing there; the list's does.
func TestInboxPaneDoesNotNameC(t *testing.T) {
	sc := newKeyScene(t)
	m := sc.m
	withClock(m)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.showViewRaw(common.ViewAgents)
	if screen := oneScreenText(m); !strings.Contains(screen, "start a new agent") {
		t.Fatalf("the list's welcome lost c:\n%s", screen)
	}
	press(m, "tab")
	if screen := oneScreenText(m); strings.Contains(screen, "start a new agent") {
		t.Errorf("the inbox names c:\n%s", screen)
	}
}

// A question that the notice repeats (the fold pane sets both) shows once, and
// a long one keeps its y/n at 60 columns.
func TestQuestionShowsOnceAndKeepsItsYN(t *testing.T) {
	sc := oneScene(t, 60, 24)
	m := sc.m
	m.closing = closeState{phase: closeConfirm, name: "wm", label: "refactor-the-queue-worker-retry-logic-now"}
	m.notice = m.closePrompt()
	screen := oneScreenText(m)
	if n := strings.Count(screen, "Close refactor"); n != 1 {
		t.Errorf("the question shows %d times:\n%s", n, screen)
	}
	if !strings.Contains(screen, "y/n") || !strings.Contains(screen, "new conversation") {
		t.Errorf("the question lost its tail:\n%s", screen)
	}
}

// The key list's notice wraps like the list's, and the scroll limit counts its rows.
func TestKeysPageNoticeWrapsAndScrollStops(t *testing.T) {
	sc := oneScene(t, 80, 24)
	m := sc.m
	press(m, "?")
	m.notice = "Couldn't show it beside Arbor: that pane is already shown by another Arbor window, in /private/tmp/claude-501/-Users-someone/0081ca35/arbor-home/worktrees/proj/wm"
	screen := oneScreenText(m)
	if strings.Contains(screen, "/private/tmp") || !strings.Contains(screen, "…/proj/wm") {
		t.Errorf("the notice on the key list:\n%s", screen)
	}
	for i := 0; i < 200; i++ {
		press(m, "j")
	}
	_, h := m.pageNote()
	if want := ui.HelpMaxScroll(m.helpFor(), m.width, h-1); m.helpScroll != want {
		t.Errorf("scrolled to %d, the last screenful starts at %d", m.helpScroll, want)
	}
	if last := oneScreenText(m); !strings.Contains(last, "is doing") {
		t.Errorf("the end of the list is not reachable with a notice under it:\n%s", last)
	}
}

// The Projects page names a missing folder by its short form.
func TestProjectsPageShortensAMissingFolder(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	got := m.addProjectFolder("/private/tmp/claude-501/-Users-someone/0081ca35/scratchpad/missing-folder/deep").problem
	if strings.Contains(got, "/private/tmp") || !strings.Contains(got, "not an existing folder") {
		t.Errorf("problem = %q", got)
	}
}
