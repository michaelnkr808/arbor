package setupscan

import (
	"strings"
	"testing"
)

func TestWrapKeepsTheSpacingOfTheText(t *testing.T) {
	got := wrapLines("  ok       gh: found and logged in to github.com with a long account name here\n", 40)
	if !strings.HasPrefix(got, "  ok       gh: ") {
		t.Errorf("spacing changed:\n%s", got)
	}
}

func TestWrapDoesNotLeaveOneShortWordAlone(t *testing.T) {
	got := wrapLines("      adding it puts it on Arbor's list as project name and copies the old session itself,\n", 60)
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); !strings.Contains(last, " ") {
		t.Errorf("the last line is one word:\n%s", got)
	}
}

func TestWrapBreaksALongPathAtASlash(t *testing.T) {
	path := "/private/tmp/claude-501/s/694928181647/scratchpad/deeper/t38-webapp"
	got := wrapLines("  [x] "+path+" is a folder you used\n", 40)
	for _, l := range strings.Split(strings.TrimRight(got, "\n"), "\n") {
		if len([]rune(l)) > 40 {
			t.Errorf("line too wide: %q", l)
		}
	}
	if strings.Contains(got, "t38-webapp") == false || strings.Contains(strings.Join(strings.Fields(got), ""), strings.ReplaceAll(path, " ", "")) == false {
		t.Errorf("the path was cut mid-name:\n%s", got)
	}
}
