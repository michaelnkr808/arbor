package tmuxdesk

import (
	"context"
	"strings"
	"testing"
)

func TestFocusMovesIntoTheShownAgent(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if err := sc.sb.Focus(context.Background()); err != nil {
		t.Fatal(err)
	}
	sc.srv.reload()
	if sc.srv.model.Active != sc.claude {
		t.Errorf("focus went to %q, want the agent's pane %q", sc.srv.model.Active, sc.claude)
	}
	if !sc.srv.ranAny("select-pane -t " + sc.claude) {
		t.Errorf("calls: %v", sc.srv.calls())
	}
}

func TestFocusRefusals(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	if err := sc.sb.Focus(context.Background()); err == nil || !strings.Contains(err.Error(), "nothing is shown") {
		t.Errorf("nothing shown: err = %v", err)
	}
	if sc.srv.ranAny("select-pane") {
		t.Error("selected a pane with nothing shown")
	}

	// The shown pane is no longer in Arbor's window (someone moved it): never
	// select it.
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.srv.reload()
	sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)].Win = sc.srv.model.Panes[sc.srv.model.paneIdx(sc.multi)].Win
	sc.srv.save()
	if err := sc.sb.Focus(context.Background()); err == nil || !strings.Contains(err.Error(), "not beside Arbor") {
		t.Errorf("moved pane: err = %v", err)
	}
	if sc.srv.ranAny("select-pane") {
		t.Error("selected a pane that is not beside Arbor")
	}

	out := newScene(t)
	out.start("")
	if err := out.sb.Focus(context.Background()); err != ErrNotInTmux {
		t.Errorf("outside tmux: err = %v", err)
	}
}
