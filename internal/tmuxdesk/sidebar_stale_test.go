package tmuxdesk

import (
	"context"
	"strings"
	"testing"
)

// These tests are about the stripes: tmux applies a pane's layout change at
// once but holds the pty size and the resize signal for about a quarter of a
// second after an earlier resize of that pane (two resizes in one command list
// are coalesced too). So showing an agent must change Arbor's pane ONCE, even
// in a window with other panes, and every layout change must read Arbor's size
// back in its own call so Arbor can draw at it without waiting for the signal.

// multiScene is a scene whose Arbor window is 190 columns wide and holds a
// second pane: Arbor's pane is 95 wide, the other 94.
func multiScene(t *testing.T) *scene {
	t.Helper()
	sc := newScene(t)
	sc.extra = sc.srv.addPaneTo(sc.arbor, "sleep", 700)
	sc.srv.model.WinW = 190
	sc.srv.model.PaneW = map[string]int{sc.arbor: 95, sc.extra: 94}
	sc.start(sc.arbor)
	return sc
}

// Showing an agent in a window with other panes opens the split at the list's
// share at once, from Arbor's own pane's width (the share is of the window, the
// split can only cut from the pane): one resize, none after it.
func TestOpenInAWindowWithOtherPanesIsOneResize(t *testing.T) {
	sc := multiScene(t)
	sc.sb.SetShare(35, 30)
	sc.srv.forgetBatches()
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)

	// 35% of 190 is 66 for the list; the pane has 95, the divider takes one:
	// the agent gets 95-66-1 = 28.
	if split := sc.srv.batchesWith("split-window -d -h -l 28 -t " + sc.arbor); len(split) != 1 {
		t.Fatalf("want one split of 28 columns for the agent, got %v", sc.srv.batches())
	}
	if err := sc.sb.Size(context.Background(), 35, 30); err != nil {
		t.Fatal(err)
	}
	if c := resizeCalls(sc); len(c) != 0 {
		t.Errorf("a second resize of Arbor's pane was made: %v", c)
	}
	// and the size Arbor will be told is read back in the split's own call
	if one := sc.srv.batchesWith("split-window"); len(one) != 1 || !strings.Contains(one[0], "arbor-size #{pane_width} #{pane_height}") {
		t.Errorf("the split's call must read Arbor's size back: %v", one)
	}
	if w, h, ok := sc.sb.TakeOwnSize(); !ok || w != 66 || h != 49 {
		t.Errorf("Arbor's pane after the open is %dx%d (%v), want 66x49", w, h, ok)
	}
}

// When the share does not fit in Arbor's pane the split is the old 60%, and
// Size leaves the width alone: resizing Arbor's pane in a window with other
// panes would move their edges too (and be a second resize).
func TestSizeNeverResizesInAWindowWithOtherPanes(t *testing.T) {
	sc := multiScene(t)
	sc.srv.model.PaneW[sc.arbor] = 60 // narrower than the 35% share's 66
	sc.srv.save()
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if split := sc.srv.batchesWith("split-window -d -h -l 60%"); len(split) != 1 {
		t.Fatalf("want the 60%% split when the share does not fit, got %v", sc.srv.batches())
	}
	for _, percent := range []int{35, 20, 50} {
		if err := sc.sb.Size(context.Background(), percent, 30); err != nil {
			t.Fatal(err)
		}
	}
	if c := resizeCalls(sc); len(c) != 0 {
		t.Errorf("Size resized Arbor's pane in a window with other panes: %v", c)
	}
	// Widen is for the panel and does what it did before: it is not Size.
	if _, _, ok := sc.sb.TakeOwnSize(); !ok {
		t.Error("the open did not report Arbor's size")
	}
}

// A share that leaves the agent too little room falls back to 60% too.
func TestOpenFallsBackWhenTheShareLeavesTheAgentTooLittle(t *testing.T) {
	sc := multiScene(t)
	sc.srv.model.PaneW[sc.arbor] = 80
	sc.srv.save()
	sc.sb.SetShare(35, 30) // list 66, agent 80-66-1 = 13: too little
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if split := sc.srv.batchesWith("split-window -d -h -l 60%"); len(split) != 1 {
		t.Fatalf("want the 60%% split, got %v", sc.srv.batches())
	}
}

// The switch in a window with other panes is one tmux call too: the first agent
// goes back and the second one's split opens at the share, Arbor's size is read
// in the same call, and Size has nothing left to do.
func TestSwitchInAWindowWithOtherPanesIsOneCall(t *testing.T) {
	sc := multiScene(t)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.sb.TakeOwnSize()
	sc.srv.forgetBatches()
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, Switched)

	one := sc.srv.batchesWith("swap-pane -d -s " + sc.claude)
	if len(one) != 1 || !strings.Contains(one[0], "split-window -d -h -l 28 -t "+sc.arbor) || !strings.Contains(one[0], "arbor-size") {
		t.Fatalf("want the put-back, the split and the size read in one call, got %v", sc.srv.batches())
	}
	if c := resizeCalls(sc); len(c) != 0 {
		t.Errorf("Arbor's pane was resized: %v", c)
	}
	if w, h, ok := sc.sb.TakeOwnSize(); !ok || w != 66 || h != 49 {
		t.Errorf("Arbor's pane after the switch is %dx%d (%v), want 66x49", w, h, ok)
	}
	if err := sc.sb.Size(context.Background(), 35, 30); err != nil || len(resizeCalls(sc)) != 0 {
		t.Errorf("Size after the switch found something to resize: %v %v", err, resizeCalls(sc))
	}
	if sc.sb.ShownPane() != sc.multi {
		t.Errorf("shown = %q, want the multi pane", sc.sb.ShownPane())
	}
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, PutBack)
}

// When the stand-in is not right beside Arbor's pane, killing it would not give
// its columns back to Arbor, so the switch takes the two steps.
func TestSwitchInAWindowWithOtherPanesTakesTwoStepsWhenTheStandInIsNotBesideArbor(t *testing.T) {
	sc := multiScene(t)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	// Someone moved the other pane between Arbor and the stand-in.
	sc.srv.reload()
	m := &sc.srv.model
	ai, ei := m.paneIdx(sc.arbor), m.paneIdx(sc.extra)
	m.Panes[ai+1], m.Panes[ei] = m.Panes[ei], m.Panes[ai+1]
	sc.srv.save()
	sc.srv.forgetBatches()
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, Switched)
	for _, b := range sc.srv.batchesWith("swap-pane -d -s " + sc.claude) {
		if strings.Contains(b, "split-window") {
			t.Errorf("the one-call switch was used although the stand-in is not beside Arbor: %s", b)
		}
	}
	if sc.sb.ShownPane() != sc.multi {
		t.Errorf("shown = %q, want the multi pane", sc.sb.ShownPane())
	}
	if _, _, ok := sc.sb.TakeOwnSize(); !ok {
		t.Error("the two-step switch did not report Arbor's size")
	}
}

// Putting the pane back reads Arbor's size in the put-back's own call: Arbor's
// pane has the window again.
func TestPutBackReportsArborsSizeFromItsOwnCall(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.sb.TakeOwnSize()
	sc.srv.forgetBatches()
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
	one := sc.srv.batchesWith("swap-pane")
	if len(one) != 1 || !strings.Contains(one[0], "arbor-size") {
		t.Fatalf("the put-back's call must read Arbor's size: %v", one)
	}
	if w, h, ok := sc.sb.TakeOwnSize(); !ok || w != 200 || h != 50 {
		t.Errorf("Arbor's pane after the put-back is %dx%d (%v), want the whole 200x50 window", w, h, ok)
	}
}

// The height counts the border row: opening an agent turns the border line on,
// which takes a row from Arbor's pane, and the size read back is after it.
func TestOpenReportsTheHeightAfterTheBorderRow(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if w, h, ok := sc.sb.TakeOwnSize(); !ok || w != 70 || h != 49 {
		t.Errorf("Arbor's pane after the open is %dx%d (%v), want 70x49", w, h, ok)
	}
}

// Widen and Restore read Arbor's size back in their own calls too.
func TestWidenAndRestoreReportArborsSize(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	ctx := context.Background()
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.sb.TakeOwnSize()
	if err := sc.sb.Widen(ctx); err != nil {
		t.Fatal(err)
	}
	if w, _, ok := sc.sb.TakeOwnSize(); !ok || w != 120 {
		t.Errorf("after Widen Arbor's width is %d (%v), want 120", w, ok)
	}
	if err := sc.sb.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	if w, _, ok := sc.sb.TakeOwnSize(); !ok || w != 70 {
		t.Errorf("after Restore Arbor's width is %d (%v), want 70", w, ok)
	}
}

// parseSizeProbe takes the size line out of a longer answer and leaves the rest.
func TestParseSizeProbe(t *testing.T) {
	w, h, rest, ok := parseSizeProbe("%7\narbor-size 66 49\n")
	if !ok || w != 66 || h != 49 || strings.TrimSpace(rest) != "%7" {
		t.Errorf("got %d %d %q %v", w, h, rest, ok)
	}
	for _, bad := range []string{"", "%7\n", "arbor-size 66\n", "arbor-size x 49\n", "arbor-size 0 49\n"} {
		if _, _, _, ok := parseSizeProbe(bad); ok {
			t.Errorf("%q was taken for a size", bad)
		}
	}
}

// With the owner's remain-on-exit on, a stand-in that is ended after the open
// failed (the marker or the swap was refused) must not stay behind as a dead
// pane in Arbor's window, and the window gets its layout back.
func TestFailedOpenLeavesNoDeadStandInWhenRemainOnExitIsOn(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail func(sc *scene)
	}{
		{"marker", func(sc *scene) { sc.srv.reload(); sc.srv.model.RefuseOpt = originOption; sc.srv.save() }},
		{"swap", func(sc *scene) { sc.srv.refuse("swap-pane") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := newScene(t)
			sc.start(sc.arbor)
			sc.sb.SetShare(35, 30)
			sc.srv.reload()
			sc.srv.model.GlobalRemain = true
			sc.srv.save()
			before := sc.srv.layout()
			tc.fail(sc)
			if _, err := sc.toggle(sc.claudeTarget(), ProgramClaude); err == nil {
				t.Fatal("expected the failed open to be reported")
			}
			sc.srv.reload()
			for _, p := range sc.srv.model.Panes {
				if p.Opts["dead"] != "" {
					t.Errorf("pane %s was left behind dead", p.ID)
				}
			}
			if after := sc.srv.layout(); after != before {
				t.Errorf("Arbor's window is not as it was:\n%s\nvs\n%s", before, after)
			}
			if sc.sb.ShownPane() != "" {
				t.Error("something is shown after a failed open")
			}
		})
	}
}
