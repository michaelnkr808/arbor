package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestProjectsPageKeepsTheFolderNameOfALongPath(t *testing.T) {
	v := SwitcherView{Rows: []SwitcherRow{{Name: "webapp", Folder: "/private/tmp/claude-501/s/694928181647/scratchpad/deep/er/t38-webapp"}}}
	for _, width := range []int{60, 80, 120} {
		page := ansi.Strip(RenderSwitcher(v, width, 30))
		if !strings.Contains(page, "t38-webapp") {
			t.Errorf("width %d: the folder name is gone:\n%s", width, page)
		}
	}
}
