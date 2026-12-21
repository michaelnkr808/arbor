package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestSwitcherSaysWhatThePersonalProjectIs(t *testing.T) {
	v := SwitcherView{Rows: []SwitcherRow{{Name: "Personal"}, {Name: "arbor", Folder: "~/code/arbor"}}}
	out := ansi.Strip(RenderSwitcher(v, 100, 24))
	if strings.Contains(out, "what Arbor opens") || !strings.Contains(out, "for agents outside any project") {
		t.Errorf("the Personal row does not say what it is for:\n%s", out)
	}
}
