package tmuxdesk

import (
	"strings"
	"testing"
)

// An agent the owner started in another window of the session Arbor runs in
// (a regression) is shown beside Arbor and put back like any other:
// Arbor is its pane, not its session. Its stand-in holds its place in that
// window, its origin is Arbor's own session, and the put-back gives both
// windows back exactly.
func TestSidebarShowsAPaneFromAnotherWindowOfArborsSession(t *testing.T) {
	sc := newScene(t)
	extra := sc.srv.addWindow("desk", "second", 1, "claude", 700)
	sc.procs[701] = 700
	sc.start(sc.arbor)
	target := Target{PaneID: extra, Session: "desk", PID: 701}
	before := sc.srv.layout()

	mustToggle(t, sc, target, ProgramClaude, Shown)
	during := sc.srv.layout()
	for _, want := range []string{"desk:0.0 " + sc.arbor, "desk:0.1 " + extra, "desk:1.0 %"} {
		if !strings.Contains(during, want) {
			t.Errorf("while shown, layout lacks %q:\n%s", want, during)
		}
	}
	if got := sc.sb.Origins()[extra]; got != "desk" {
		t.Errorf("Origins = %v, want the pane to come from desk", sc.sb.Origins())
	}
	mustToggle(t, sc, target, ProgramClaude, PutBack)
	if after := sc.srv.layout(); after != before {
		t.Errorf("not restored exactly:\n%s\nvs\n%s", before, after)
	}
	// Arbor's own pane is still never shown.
	if _, err := sc.toggle(Target{PaneID: sc.arbor, Session: "desk", PID: 101}, ProgramClaude); err == nil || !strings.Contains(err.Error(), "own pane") {
		t.Errorf("Arbor's own pane: err = %v", err)
	}
}
