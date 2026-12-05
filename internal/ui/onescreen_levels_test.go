package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A child project's rows are pushed in one step per level, but a narrow list
// gives up the indent before it cuts the name to nothing.
func TestLevelIndentKeepsNamesReadable(t *testing.T) {
	for _, width := range []int{28, 38, 58} {
		for level := 0; level <= 6; level++ {
			row := OneRow{Kind: OneAgent, Letter: "J", Name: "fix-login-flow", State: "work", Class: OneWorking, Level: level}
			line := ansi.Strip(renderOneRow(row, width))
			if w := ansi.StringWidth(line); w != width {
				t.Errorf("width %d level %d: the row is %d wide: %q", width, level, w, line)
			}
			if !strings.Contains(line, "fix-l") {
				t.Errorf("width %d level %d: the name is cut to nothing: %q", width, level, line)
			}
			head := ansi.Strip(renderOneRow(OneRow{Kind: OneProject, Name: "settings-service", Level: level}, width))
			if !strings.Contains(head, "settin") {
				t.Errorf("width %d level %d: the heading's name is cut to nothing: %q", width, level, head)
			}
		}
	}
	if LevelIndent(1, 58) != 2 || LevelIndent(2, 58) != 4 || LevelIndent(0, 28) != 0 {
		t.Errorf("one level is two columns: %d %d", LevelIndent(1, 58), LevelIndent(2, 58))
	}
	if got := LevelIndent(6, 28); got > 6 {
		t.Errorf("a deep level in a 30 column list takes %d columns", got)
	}
}
