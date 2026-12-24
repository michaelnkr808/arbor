package app

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
)

func TestFillingTheWindowKeepsTheShownAgentsQuietMark(t *testing.T) {
	f := &fakeZoomTmux{ownWin: "@1", paneWin: "@1"}
	sc := zoomScene(t, f)
	sc.shownBesideArbor()
	a := sc.m.agents.Inner()
	pane, name := sc.m.agents.ShownPaneID(), ""
	for i, s := range a.Sessions {
		if a.TmuxPanes[s.ID] == pane {
			name, a.Sessions[i].State = a.TmuxNames[s.ID], claudecode.StateWorking
		}
	}
	if name == "" {
		t.Fatalf("no agent in the shown pane %s: %v", pane, a.TmuxPanes)
	}
	now := time.Now()
	a.QuietAfter, a.Now = 20*time.Minute, func() time.Time { return now }
	look := func(print string) {
		sc.m.agents.ApplyQuiet(agentsview.QuietResult{Ran: true, Prints: map[string]string{name: print}, Panes: map[string]agentsview.PaneLook{name: {ID: pane, Size: "100x40"}}}, now)
	}
	look("before")
	now = now.Add(time.Hour)
	look("before")
	press(sc.m, "f")
	press(sc.m, "f")
	if f.zoomed || len(f.calls) != 4 {
		t.Fatalf("not there and back: %v", f.calls)
	}
	look("drawn again")
	if track := a.Quiet[name]; track == nil || !track.Marked {
		t.Errorf("the quiet mark is gone after filling the window and back: %+v", track)
	}
}
