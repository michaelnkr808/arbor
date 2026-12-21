package ui

import (
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// popupCases draws every pop-up panel with a selected row, so the look can be
// checked at each size.
func popupCases(w, h int) map[string]string {
	return map[string]string{
		"Keys in Agents": RenderHelp(HelpView{Title: "Agents", Keys: []HelpKey{{Keys: "↵", Does: "open"}, {Keys: "j/k", Does: "move"}}}, w, h),
		"Projects": RenderSwitcher(SwitcherView{Rows: []SwitcherRow{
			{Name: "Personal"}, {Name: "arbor", Folder: "~/code/arbor"}}, Cursor: 1}, w, h),
		"Start an agent": RenderAgentPicker(AgentPicker{Choices: []PickerChoice{
			{Name: "Claude Code (plain)"},
			{Name: "Lead", Skip: true, Detail: "prompt ~/lead.md"}}, Cursor: 1, Folder: "~/proj", Perms: true}, w, h),
		"Review with which identity?": RenderReviewPicker(ReviewPicker{Rows: []ReviewPickerRow{
			{Name: "Reviewer", Backend: "codex", Model: "default"}, {Name: "Broken", Bad: true}}, Cursor: 1,
			Target: "feature against main", Reason: "needs codex"}, w, h),
	}
}

func TestPopupsUseTheOneScreenLook(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		for title, out := range popupCases(size[0], size[1]) {
			plain := ansi.Strip(out)
			lines := strings.Split(plain, "\n")
			if len(lines) > size[1] {
				t.Errorf("%s at %dx%d: %d rows", title, size[0], size[1], len(lines))
			}
			top := ""
			for _, l := range lines {
				if strings.Contains(l, "╭") {
					top = l
				}
				if ansi.StringWidth(l) > size[0] {
					t.Errorf("%s at %dx%d: row too wide: %q", title, size[0], size[1], l)
				}
			}
			if !strings.Contains(top, " "+title+" ") {
				t.Errorf("%s at %dx%d: title is not in the top border: %q", title, size[0], size[1], top)
			}
			if strings.Contains(out, "\x1b[7m") || strings.Contains(plain, "▸") {
				t.Errorf("%s at %dx%d: old cursor drawn", title, size[0], size[1])
			}
			if !strings.Contains(plain, "Esc") {
				t.Errorf("%s at %dx%d: no hint line", title, size[0], size[1])
			}
			if os.Getenv("POPUP_DUMP") != "" {
				t.Logf("\n%s %dx%d\n%s", title, size[0], size[1], plain)
			}
		}
	}
}

func TestPopupSelectedRowHasTheAmberBar(t *testing.T) {
	out := RenderSwitcher(SwitcherView{Rows: []SwitcherRow{{Name: "a"}, {Name: "b"}}, Cursor: 1}, 80, 24)
	if strings.Count(out, "▎") != 1 {
		t.Errorf("want exactly one bar, got %d", strings.Count(out, "▎"))
	}
}
