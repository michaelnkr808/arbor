package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The cursor of every text box is a still amber block, whichever of Focus and
// the styling came first (it used to blink as reversed text when the styling
// was applied before Focus).
func TestNewInputCursorIsAStillAmberBlockAfterFocus(t *testing.T) {
	withColour(t)
	in := NewInput()
	in.SetValue("ab")
	in.SetCursor(1)
	if cmd := in.Focus(); cmd != nil {
		t.Error("a still cursor has no blink timer to start")
	}
	// the library draws a focused cursor as its Style, reversed: amber on top
	want := lipgloss.NewStyle().Foreground(ThemeAccent).Background(ThemeBG).Inline(true).Reverse(true).Render("b")
	if view := in.View(); !strings.Contains(view, want) {
		t.Errorf("focused cursor is not the amber block %q:\n%q", want, view)
	}
	if !strings.Contains(want, ";200;150;102") || !strings.Contains(want, "7;") { // reverse, and the accent #c89666
		t.Errorf("the cursor style is not reversed amber: %q", want)
	}
	// it does not blink: a blink message changes nothing
	before := in.View()
	in, _ = in.Update(cursor.BlinkMsg{})
	if in.View() != before {
		t.Error("the cursor changed on a blink message")
	}
	// blurred, it is gone; focused again, it is back
	in.Blur()
	if view := in.View(); strings.Contains(view, want) {
		t.Errorf("an unfocused box still shows the cursor: %q", view)
	}
	in.Focus()
	if view := in.View(); !strings.Contains(view, want) {
		t.Errorf("cursor did not come back with Focus: %q", view)
	}
}

// No project is "open": the Projects
// page marks none, never says "switch", and names Enter's "go to" and c.
func TestProjectsPageMarksNoProjectAndNeverSaysSwitch(t *testing.T) {
	v := SwitcherView{Rows: []SwitcherRow{{Name: "a-very-long-project-name-indeed", Folder: "~/x"}, {Name: "beta", Folder: "~/b"}}}
	out := ansi.Strip(RenderSwitcher(v, 100, 24))
	if strings.Contains(out, "●") || strings.Contains(strings.ToLower(out), "switch") {
		t.Errorf("the page still marks an open project or says switch:\n%s", out)
	}
	if !strings.Contains(out, "↵ go to") || !strings.Contains(out, "c start agent") {
		t.Errorf("the page does not name Enter's go-to and c:\n%s", out)
	}
}

func TestSwitcherRendersRowsAndStaysInsideTheWindow(t *testing.T) {
	v := SwitcherView{
		Rows: []SwitcherRow{{Name: "Personal"}, {Name: "arbor", Folder: "~/code/arbor"}},
	}
	for _, size := range [][2]int{{80, 24}, {30, 12}} {
		out := RenderSwitcher(v, size[0], size[1])
		lines := strings.Split(out, "\n")
		if len(lines) > size[1] {
			t.Errorf("%dx%d: %d lines", size[0], size[1], len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > size[0] {
				t.Errorf("%dx%d: line too wide: %q", size[0], size[1], l)
			}
		}
	}
	if out := ansi.Strip(RenderSwitcher(v, 80, 24)); !strings.Contains(out, "~/code/arbor") || !strings.Contains(out, "no folder") {
		t.Errorf("rows missing:\n%s", out)
	}
}

// The Projects page's box sits at the top, under the page's title line, not in
// the middle (or the bottom) of a tall window.
func TestProjectsBoxSitsAtTheTop(t *testing.T) {
	out := strings.Split(ansi.Strip(RenderSwitcher(SwitcherView{Rows: []SwitcherRow{{Name: "a", Folder: "~/a"}}}, 160, 44)), "\n")
	at := -1
	for i, l := range out {
		if strings.Contains(l, "Projects") {
			at = i
			break
		}
	}
	if at < 0 || at > 2 {
		t.Errorf("the box starts on row %d of %d", at, len(out))
	}
}
