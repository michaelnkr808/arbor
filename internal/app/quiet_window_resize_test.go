package app

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestAWindowResizeThereAndBackKeepsTheShownAgentsQuietMark(t *testing.T) {
	e := newDiffEnv(t)
	oneOnAt(e.m, 160, 45)
	e.m.agents.UseLiveSidebar(&fakeShown{origins: map[string]string{"%400": "arbor-live-one"}})
	a := e.m.agents.Inner()
	a.CodexPanes = []agentsview.CodexPane{{Name: "arbor-live-one", PaneID: "%400", State: agentsview.CodexWorking}}
	a.QuietAfter = 20 * time.Minute
	now := time.Now()
	a.Now = func() time.Time { return now }
	look := func(print string) {
		e.m.agents.ApplyQuiet(agentsview.QuietResult{Ran: true, Prints: map[string]string{"arbor-live-one": print},
			Panes: map[string]agentsview.PaneLook{"arbor-live-one": {ID: "%400", Size: "100x45"}}}, now)
	}
	marked := func() bool {
		tr := a.Quiet["arbor-live-one"]
		return tr != nil && tr.Marked
	}
	look("before")
	now = now.Add(23 * time.Minute)
	look("before")
	if !marked() {
		t.Fatal("not quiet before the resize")
	}
	e.m.Update(tea.WindowSizeMsg{Width: 160, Height: 45})
	look("drawn again")
	if !marked() {
		t.Error("a resize there and back ended the quiet mark")
	}
}
