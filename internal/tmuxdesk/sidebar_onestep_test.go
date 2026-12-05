package tmuxdesk

import (
	"context"
	"strings"
	"testing"
)

// Opening an agent beside Arbor must change the size of Arbor's pane once:
// the split is made at the list's final width, so the Size call that follows
// finds nothing to resize. (Each size change makes Arbor redraw, and two in a
// row flickered.)
func TestShowOpensTheSplitAtTheListShareAndSizeThenResizesNothing(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)

	// 35% of the 200 column window is 70 for Arbor, one column for the
	// divider, so the agent gets 129.
	var splits []string
	for _, c := range sc.srv.calls() {
		if strings.HasPrefix(c, "split-window") {
			splits = append(splits, c)
		}
	}
	if len(splits) != 1 || !strings.Contains(splits[0], "-l 129 ") {
		t.Fatalf("want one split-window with the agent's 129 columns, got %v", splits)
	}
	if err := sc.sb.Size(context.Background(), 35, 30); err != nil {
		t.Fatal(err)
	}
	if calls := resizeCalls(sc); len(calls) != 0 {
		t.Errorf("Size after the show must not resize Arbor's pane again, got %v", calls)
	}
	sc.srv.reload()
	if w := sc.srv.model.PaneW[sc.arbor]; w != 70 {
		t.Errorf("Arbor's pane is %d columns wide, want 70", w)
	}
}

// The border row (the top line of the label) is switched on by the same tmux
// call as the split, ahead of it, so the window does not shrink by a row in a
// second step. SetLabel afterwards finds the border already on.
func TestShowTurnsTheBorderOnBeforeTheSplitInOneCall(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	calls := sc.srv.calls()
	border, split := -1, -1
	for i, c := range calls {
		if strings.HasPrefix(c, "set-option -w") && strings.Contains(c, "pane-border-status top") && border < 0 {
			border = i
		}
		if strings.HasPrefix(c, "split-window") {
			split = i
		}
	}
	if border < 0 || split != border+2 { // the border, Arbor's own pane's text, then the split
		t.Fatalf("want the border switched on right before the split, got %v", calls)
	}
	if err := sc.sb.SetLabel(context.Background(), "agent one"); err != nil {
		t.Fatal(err)
	}
	// the old border setting was written down once, before it was changed
	prevWrites := 0
	for _, c := range sc.srv.calls() {
		if strings.Contains(c, borderPrevOption) && strings.HasPrefix(c, "set-option -w") && !strings.Contains(c, " -u ") {
			prevWrites++
		}
	}
	if prevWrites != 1 {
		t.Errorf("the old border setting was written down %d times, want once", prevWrites)
	}
	// putting the agent back gives the window its old (unset) border
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
	sc.srv.reload()
	for _, w := range sc.srv.model.Wins {
		if _, ok := w.Opts["pane-border-status"]; ok {
			t.Errorf("window %s still has pane-border-status after the put-back", w.ID)
		}
		if _, ok := w.Opts[borderPrevOption]; ok {
			t.Errorf("window %s still has the border memory after the put-back", w.ID)
		}
	}
}

// A show that fails at the split leaves the window's border as it was.
func TestFailedSplitGivesTheBorderBack(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	sc.srv.refuse("split-window")
	if _, err := sc.toggle(sc.claudeTarget(), ProgramClaude); err == nil {
		t.Fatal("Toggle succeeded with the split refused")
	}
	sc.srv.reload()
	for _, w := range sc.srv.model.Wins {
		if _, ok := w.Opts["pane-border-status"]; ok {
			t.Errorf("window %s still has pane-border-status after a failed show", w.ID)
		}
		if _, ok := w.Opts[borderPrevOption]; ok {
			t.Errorf("window %s still has the border memory after a failed show", w.ID)
		}
	}
}

// Without a share the split is the old 60% one and Size resizes afterwards,
// and a window with other panes keeps that old way too (the share is of the
// whole window).
func TestShowWithoutAShareKeepsTheSixtyPercentSplit(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	for _, c := range sc.srv.calls() {
		if strings.HasPrefix(c, "split-window") && !strings.Contains(c, "-l 60% ") {
			t.Errorf("want the 60%% split without a share, got %q", c)
		}
	}
	if err := sc.sb.Size(context.Background(), 35, 30); err != nil || len(resizeCalls(sc)) != 1 {
		t.Errorf("Size must still resize when the split was not at the share: %v %v", err, resizeCalls(sc))
	}
}

// RestoreSize after a show that opened at the share still gives Arbor's pane
// the width it had before the show.
func TestRestoreSizeAfterAShareSplitGivesTheOldWidthBack(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if err := sc.sb.Size(context.Background(), 35, 30); err != nil {
		t.Fatal(err)
	}
	if err := sc.sb.RestoreSize(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := resizeCalls(sc)
	if len(calls) != 1 || !strings.Contains(calls[0], "-t "+sc.arbor) || !strings.Contains(calls[0], "-x 200") {
		t.Errorf("RestoreSize must give back the 200 columns Arbor had (the whole window), got %v", calls)
	}
}
