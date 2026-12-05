package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The identity pop-up mixes rows with a fold mark and rows without one. The
// names must start in the same column, and a variant keeps its nesting.
func TestPickerMenuTopLevelNamesShareOneColumn(t *testing.T) {
	picker := AgentPicker{
		Choices: []PickerChoice{{Name: "Claude Code · sonnet · new worktree"}},
		Folder:  "~/proj",
		Menu: &PickerMenu{Title: "Identity", Cursor: 0, Fold: "space open/close", Choices: []PickerChoice{
			{Name: "  none (plain Claude Code)", Detail: "plain"},
			{Name: "▸ Lead", Detail: "claude code"},
			{Name: "▾ Worker", Detail: "claude code"},
			{Name: "  └ Research lead", Detail: "variant of Lead"},
			{Name: "  New identity…", Detail: "make one"},
		}},
	}
	// each row is matched by its name and detail, so the column is of the
	// pop-up row and not of a word that happens to appear elsewhere
	rows := map[string]string{
		"none":     "none (plain Claude Code)   plain",
		"Lead":     "Lead   claude code",
		"Worker":   "Worker   claude code",
		"New":      "New identity…   make one",
		"Research": "Research lead   variant of Lead",
	}
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		out := ansi.Strip(RenderAgentPicker(picker, size[0], size[1]))
		col := map[string]int{}
		for key, pat := range rows {
			for _, l := range strings.Split(out, "\n") {
				if i := strings.Index(l, pat); i >= 0 {
					col[key] = ansi.StringWidth(l[:i])
					break
				}
			}
			if _, ok := col[key]; !ok {
				t.Fatalf("%dx%d: row %q not drawn:\n%s", size[0], size[1], pat, out)
			}
		}
		if col["none"] != col["Lead"] || col["Lead"] != col["Worker"] || col["Worker"] != col["New"] {
			t.Errorf("%dx%d: name columns differ: none=%d Lead=%d Worker=%d New=%d\n%s", size[0], size[1],
				col["none"], col["Lead"], col["Worker"], col["New"], out)
		}
		// the variant's name sits two columns in from its base's name
		if got, want := col["Research"], col["Lead"]+2; got != want {
			t.Errorf("%dx%d: variant column %d, want %d\n%s", size[0], size[1], got, want, out)
		}
	}
}
