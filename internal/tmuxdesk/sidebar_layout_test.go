package tmuxdesk

import (
	"context"
	"errors"
	"testing"
)

// showThenLoseStandIn shows the multi-pane agent beside Arbor and then removes
// its stand-in, so that putting it back has to join the window it came from
// (the one path that gives the window its old layout with select-layout).
func showThenLoseStandIn(t *testing.T, sc *scene) {
	t.Helper()
	sc.srv.addPaneTo(sc.multi, "tail", 650)
	sc.srv.model.win(sc.srv.model.Panes[sc.srv.model.paneIdx(sc.multi)].Win).Layout = "multi-two"
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, Shown)
	sc.srv.reload()
	for _, p := range sc.srv.model.Panes {
		if p.Opts["@arbor-holder"] == sc.multi {
			i := sc.srv.model.paneIdx(p.ID)
			sc.srv.model.Panes = append(sc.srv.model.Panes[:i], sc.srv.model.Panes[i+1:]...)
			break
		}
	}
	sc.srv.save()
}

// When tmux will not restore the window's layout after the pane is joined back,
// the pane still counts as put back (Arbor lets go of it), and the layout
// problem comes back as a LayoutError for the caller to tell the owner.
func TestPutBackReportsALayoutFailureButStillPutsThePaneBack(t *testing.T) {
	sc := newScene(t)
	home := sc.srv.model.Panes[sc.srv.model.paneIdx(sc.multi)].Win
	showThenLoseStandIn(t, sc)
	sc.srv.refuse("select-layout")

	out, err := sc.toggle(sc.multiTarget(), ProgramClaude)
	var le *LayoutError
	if !errors.As(err, &le) {
		t.Fatalf("err = %v, want a LayoutError", err)
	}
	if out != PutBack {
		t.Errorf("outcome = %v, want PutBack", out)
	}
	if sc.sb.ShownPane() != "" {
		t.Error("the pane is back but Arbor still thinks it is shown")
	}
	sc.srv.reload()
	p := sc.srv.model.Panes[sc.srv.model.paneIdx(sc.multi)]
	if p.Opts[originOption] != "" {
		t.Error("the marker was left on the pane")
	}
	if p.Win != home {
		t.Errorf("the pane is in window %s, want its own window %s", p.Win, home)
	}
}

// The same on start up: RestoreMarked counts the pane and hands back the
// layout problem.
func TestRestoreMarkedCountsAPaneWhoseLayoutFailed(t *testing.T) {
	sc := newScene(t)
	showThenLoseStandIn(t, sc)
	sc.srv.refuse("select-layout")

	next := NewSidebar(sc.d) // a later Arbor; the first one is gone
	next.OwnPID = func() int { return 5555 }
	n, err := next.RestoreMarked(context.Background())
	var le *LayoutError
	if !errors.As(err, &le) {
		t.Fatalf("err = %v, want a LayoutError", err)
	}
	if n != 1 {
		t.Errorf("put back = %d, want 1", n)
	}
	sc.srv.reload()
	if sc.srv.model.Panes[sc.srv.model.paneIdx(sc.multi)].Opts[originOption] != "" {
		t.Error("the marker was left on the pane")
	}
}
