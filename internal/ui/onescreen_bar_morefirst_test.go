package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestMoreFirstGivesUpMoreAndTheCountBeforeAKey(t *testing.T) {
	parts := Hints("Esc closes", "↵ edit", "␣ change", "[ ] tabs", "/ search", "{ } sections")
	b := OneBar{Parts: parts, Width: 80, MaxKeys: 6, MoreFirst: true}
	line := ansi.Strip(RenderOneBar(b))
	if !strings.Contains(line, "{ } sections") || strings.Contains(line, ": more") || strings.Contains(line, "none need you") {
		t.Errorf("at 80: %q", line)
	}
	b.Width = 120
	if line := ansi.Strip(RenderOneBar(b)); !strings.Contains(line, "{ } sections") || !strings.Contains(line, ": more") || !strings.Contains(line, "none need you") {
		t.Errorf("at 120: %q", line)
	}
	b.Width, b.MoreFirst = 80, false
	if line := ansi.Strip(RenderOneBar(b)); strings.Contains(line, "{ } sections") || !strings.Contains(line, ": more") {
		t.Errorf("without MoreFirst at 80: %q", line)
	}
	b.MoreFirst, b.Needs = true, 2
	if line := ansi.Strip(RenderOneBar(b)); !strings.Contains(line, "2 need you") || !strings.Contains(line, "/ search") || strings.Contains(line, ": more") {
		t.Errorf("a count above zero stays and : more goes first: %q", line)
	}
}
