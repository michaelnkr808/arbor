package app

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/michaelnkr808/arbor/internal/common"
)

func TestFWorksWhileAnotherWindowHoldsTheProject(t *testing.T) {
	f := &fakeZoomTmux{ownWin: "@1", paneWin: "@1"}
	sc := zoomScene(t, f)
	sc.shownBesideArbor()
	sc.m.hold.elsewhere = true
	press(sc.m, "f")
	if !f.zoomed {
		t.Fatalf("f on a held project did not zoom; notice %q", sc.m.notice)
	}
}

func TestAClickOnAnotherRowReadsItsPreviewAtOnce(t *testing.T) {
	e := newPreviewEnv(t)
	goView(e.m, common.ViewAgents)
	e.m.agents.Inner().OtherOpen = true
	e.m.View()
	x, y := cellOf(t, e.m, "arbor-live-one")
	_, cmd := e.m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	feed(e.m, cmd)
	if row, ok := e.m.agents.CursorRow(); !ok || row.Name != "arbor-live-one" {
		t.Fatalf("the click did not move the cursor to arbor-live-one: %v", row)
	}
	caps := e.captures(t)
	if len(caps) != 1 || caps[0][3] != "%400" {
		t.Fatalf("the clicked agent was not read at once: %q", caps)
	}
	if e.m.agents.Inner().Preview.Name != "arbor-live-one" {
		t.Fatalf("preview is of %q", e.m.agents.Inner().Preview.Name)
	}
}
